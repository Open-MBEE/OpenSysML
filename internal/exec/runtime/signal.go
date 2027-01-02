package runtime

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Message is a signal instance in flight.
//
// SignalType names the message's type: the type the send statement named, or
// the scalar type of the value it evaluated to. An accept whose parameter is
// typed consumes only messages of that type, so two sends of different types
// reach different accepts regardless of the order they were posted in.
//
// Target names the receiving node of the sending behavior a `send m to r`
// addressed; a consumer accepts a message addressed to itself or to no one.
//
// Port names the port the message reached — the peer end a `via p` send routed
// to, or the port an addressed send resolved to — and only an accept on that
// port consumes it, keeping port-routed and addressed traffic separate.
//
// Object identifies the object the message reached, 0 for none, and Delivery
// what of that destination a consumer must satisfy to take the message.
//
// PortID identifies the port object the message reached, 0 where the run holds
// none. A binding connector makes a boundary port and an inner port one object,
// so an accept on either port takes a message that reached the other.
type Message struct {
	// Serial is the bus's number for the message, unique within a context's run; 0 for none.
	Serial     uint64
	SignalType string
	// Signal is the definition SignalType resolved to when the send was built,
	// nil where the message's type is known only as a name. An accept matches it
	// by conformance, so a subtype message satisfies a supertype accept and
	// same-named definitions of different packages stay apart.
	Signal *symbols.Symbol
	// Signals are the further definitions the message is an instance of beside
	// Signal: the other types of a payload declared with several (`of p : X, Y`,
	// KerML 7.3.4.2). An accept matches when any of them conforms.
	Signals []*symbols.Symbol
	// Event is the feature the message was sent from (`send shutDown to x`), nil
	// where none or unresolved; EventName is its written name, the fallback then.
	// EventObject is the occurrence that feature held when sent, or the object
	// performing a behavioral feature (`send alert()`), 0 for none: two parts of
	// one type hold their own occurrences of the one declared event.
	Event       *symbols.Symbol
	EventName   string
	EventObject int64
	Target      string
	Port        string
	Object      int64
	PortID      int64
	Delivery    DeliveryKind
	// TypedByAccept marks a message queued by name alone from outside the model
	// (QueuedEvent.Signal) that names no signal definition where its sender
	// stands: the accept that takes it, matching it by name, types it by the
	// definition the accept's own name denotes in the scope the accept is written
	// in, so that its payload binds as a sent occurrence's does.
	TypedByAccept bool
	// Sender, SenderPerformance and SenderPort are the object, performance and port
	// it was sent from (0 for none); SentAt the clock's time; Transfer its Transfer object.
	Sender            int64
	SenderPerformance int64
	SenderPort        int64
	SentAt            float64
	Transfer          int64
	// Payload binds features of the message's type by name, as the send's arguments did.
	Payload map[string]Value
	// Value is the one value a send of an expression carries (`send 7`, `send d`),
	// the occurrence `send new T(…)` constructed, or the one an accept built from
	// Payload; nil until any.
	Value *Value
	// dependence is the choice points the payload stood on where it was sent
	// (order_marks.go), which what an accept binds from it stands on.
	dependence []int64
}

// DeliveryKind is what a message's destination resolved to, and so what a
// consumer must match: an unaddressed message resolved nothing and any consumer
// may take it, while every addressed or routed one names a destination in full.
type DeliveryKind uint8

const (
	// deliverAnyone is a message no send addressed, such as one injected from
	// outside the model: it has no destination to hold a consumer to.
	deliverAnyone DeliveryKind = iota
	// deliverPort is the port of an object, reached by a connection or addressed.
	deliverPort
	// deliverPortReceiver is a receiver of an object reached through a port.
	deliverPortReceiver
	// deliverReceiver is the receiving node named within an object.
	deliverReceiver
	// deliverObject is an object itself, whichever of its consumers accepts.
	deliverObject
	// deliverEvent is the target event of the message of an interaction that posted
	// it: the interaction takes it there, so no accept or transition does, at an
	// earlier event of the lifeline either (SysML 9.2.9.2.3).
	deliverEvent
)

// Call is the payload of an eventCall: the operation invoked, its declaration as
// a behavior member of the machine's owner (nil when it declares none) and the
// arguments.
type Call struct {
	Operation string
	Declared  *symbols.Symbol
	Args      map[string]Value
}

// PostMessage puts a message on the context-wide bus, where every executor
// sharing this context can see it. Actions and state machines communicate
// through this bus rather than through per-executor queues, so a message a
// state machine's entry action sends can be accepted by one of its transitions.
//
// A message posted with a destination but no Delivery — one injected from
// outside the model — is held to the destination it names.
func (ctx *Context) PostMessage(msg Message) {
	ctx.enqueue(msg, nil, nil)
}

// postFrom puts a message the object from sent on the bus as PostMessage does,
// beginning the Transfer the send starts; from is nil for one from outside the run.
func (ctx *Context) postFrom(msg Message, from *Instance, behavior *symbols.Symbol) error {
	msg.Sender, msg.SentAt = objectID(from), ctx.clock.Now()
	if err := ctx.beginTransfer(&msg); err != nil {
		return err
	}
	ctx.enqueue(msg, from, behavior)
	return nil
}

// enqueue puts msg on the bus, recording the sender and behavior in the trace.
func (ctx *Context) enqueue(msg Message, from *Instance, behavior *symbols.Symbol) {
	if msg.Delivery == deliverAnyone {
		msg.Delivery = deliveryOf(msg)
	}
	ctx.messageSerial++
	msg.Serial = ctx.messageSerial
	ctx.messages = append(ctx.messages, msg)
	ctx.bus.posts++
	ctx.workChanged()
	if ctx.trace != nil {
		target, _ := ctx.Instance(msg.Object)
		ctx.trace.RecordSend(TraceOrigin{At: ctx.clock.now, Object: from, Behavior: behavior}, msg, target)
	}
}

// acceptedEventName names what an accepted message carries: the event feature
// it was sent from, else its signal type.
func acceptedEventName(msg Message) string {
	if msg.EventName != "" {
		return msg.EventName
	}
	return msg.SignalType
}

// addressedTo reports whether the message was sent to the object itself
// (`send m to obj`), leaving which of the object's behaviors takes it open.
func (m Message) addressedTo(object int64) bool {
	return m.Delivery == deliverObject && object != 0 && m.Object == object
}

// deliveryOf is what the fields of a message name as its destination, most
// specific first: only a message naming nothing is open to any consumer.
func deliveryOf(msg Message) DeliveryKind {
	switch {
	case msg.Port != "" && msg.Target != "":
		return deliverPortReceiver
	case msg.Port != "":
		return deliverPort
	case msg.Target != "":
		return deliverReceiver
	case msg.Object != 0:
		return deliverObject
	}
	return deliverAnyone
}

// takeMessage removes and returns the oldest message satisfying match. Messages
// that do not match keep their place in the queue, so a consumer looking for
// one type does not consume or reorder another's. A match probing the machines
// may post and drop messages behind the one it examines; those are visited too.
func (ctx *Context) takeMessage(match func(Message) bool) (Message, bool) {
	for i := 0; i < len(ctx.messages); i++ {
		if msg := ctx.messages[i]; match(msg) {
			ctx.messages = append(ctx.messages[:i], ctx.messages[i+1:]...)
			ctx.bus.cuts++
			return msg, true
		}
	}
	return Message{}, false
}

// busSerials counts the messages posted to the bus and the cuts that removed or
// replaced messages: between two marks with equal cuts the bus has only grown.
type busSerials struct {
	posts, cuts uint64
}

// pendingMemo is a machine's memoized poll of the bus for a message it takes:
// the answer, and the marks it holds under. It stands while nothing it depends on
// moved: the bus, the machine and what runs under it and, where the scan read
// them, the objects' data (a via path, an event subsetted, a sibling's guard)
// and the other behaviors' work (where they are parked, which a drop depends on).
type pendingMemo struct {
	valid     bool
	bus       busSerials
	writes    uint64
	work      uint64
	machine   uint64
	readsData bool
	readsWork bool
	// scanned is how many messages the scan examined; a bus that only grew since
	// needs the rest examined.
	scanned int
	msg     Message
	ok      bool
}

// notePollReadsData records that the poll under way, if any, read the objects' data.
func (ctx *Context) notePollReadsData() {
	if ctx.polling != nil {
		ctx.polling.readsData = true
	}
}

// notePollReadsWork records that the poll under way, if any, read where the
// other behaviors stand.
func (ctx *Context) notePollReadsWork() {
	if ctx.polling != nil {
		ctx.polling.readsWork = true
	}
}

// PendingMessages returns the messages still in flight, oldest first.
func (ctx *Context) PendingMessages() []Message {
	out := make([]Message, len(ctx.messages))
	copy(out, ctx.messages)
	return out
}

// readingMail has the accepts of the do behavior about to run read mail, its
// machine's dispatch to it, in place of the bus, until the returned func is called.
func (ctx *Context) readingMail(mail *[]Message) func() {
	saved := ctx.mail
	ctx.mail = mail
	return func() { ctx.mail = saved }
}

// acceptable returns the messages an accept may take now, oldest first: those
// in flight on the bus, or the mail a do behavior under way was dispatched.
func (ctx *Context) acceptable() []Message {
	if ctx.mail != nil {
		return slices.Clone(*ctx.mail)
	}
	return ctx.PendingMessages()
}

// takeAcceptable is takeMessage over the messages an accept may take now.
func (ctx *Context) takeAcceptable(match func(Message) bool) (Message, bool) {
	if ctx.mail == nil {
		return ctx.takeMessage(match)
	}
	for i, msg := range *ctx.mail {
		if match(msg) {
			*ctx.mail = slices.Delete(*ctx.mail, i, i+1)
			return msg, true
		}
	}
	return Message{}, false
}

// SignalDefinitionKinds are the definitions a signal is declared as: what an
// accept may be typed by and a send may carry. A behavior definition is neither.
var SignalDefinitionKinds = []symbols.SymbolKind{
	symbols.SymbolAttributeDef,
	symbols.SymbolItemDef,
	symbols.SymbolOccurrenceDef,
	symbols.SymbolPartDef,
	symbols.SymbolIndividualDef,
	symbols.SymbolEnumerationDef,
	symbols.SymbolMetadataDef,
}

// IsSignalDefinition reports whether a symbol declares a definition a signal may
// be typed by, one of SignalDefinitionKinds.
func IsSignalDefinition(sym *symbols.Symbol) bool {
	return isDefinitionSymbol(sym) && slices.Contains(SignalDefinitionKinds, sym.Kind)
}

// SignalMessage builds the message `send Signal(args) to <object>` posts, for PostMessage;
// a nil object is one anyone may take, an argument no feature of the signal admits is refused.
// An element that is no signal definition (see SignalDefinitionKinds) is refused with
// errNotASignal.
func (ctx *Context) SignalMessage(signal *symbols.Symbol, args map[string]Value, to *Instance) (Message, error) {
	if !IsSignalDefinition(signal) {
		return Message{}, fmt.Errorf("%w: %s", errNotASignal, SymbolText(signal))
	}
	features := ctx.FeaturesOf(signal)
	payload := make(map[string]Value, len(args))
	for _, name := range sortedArgNames(args) {
		feat := carriedFeature(features, name)
		if feat == nil {
			return Message{}, fmt.Errorf("%w: %s carries no feature %q%s",
				errSignalArgument, SymbolText(signal), name, carriedFeaturesNote(features))
		}
		arg := args[name]
		what := func() string { return SymbolText(signal) + "." + name }
		if err := ctx.checkAdmits(feat, what, &arg, admitWritten); err != nil {
			return Message{}, fmt.Errorf("%w: %w", errSignalArgument, err)
		}
		payload[name] = arg
	}
	msg := NamedSignalMessage(signal.Name, to)
	msg.Signal, msg.Payload = signal, payload
	return msg, nil
}

// NamedSignalMessage builds the message a send of a signal no declaration types
// posts: matched by name alone, addressed to the object when there is one.
func NamedSignalMessage(name string, to *Instance) Message {
	msg := Message{SignalType: name}
	if addr, ok := objectAddress(objectID(to)); ok {
		msg.Object, msg.Delivery = addr.Object, addr.Delivery
	}
	return msg
}

// sortedArgNames lists the argument names in a stable order.
func sortedArgNames(args map[string]Value) []string {
	names := make([]string, 0, len(args))
	for name := range args {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// carriedFeature is the feature of the name, nil when none has it.
func carriedFeature(features []EffectiveFeature, name string) *EffectiveFeature {
	for i := range features {
		if features[i].Name == name {
			return &features[i]
		}
	}
	return nil
}

// carriedFeaturesNote names the features a signal carries, for an argument error.
func carriedFeaturesNote(features []EffectiveFeature) string {
	if len(features) == 0 {
		return " (it carries none)"
	}
	names := make([]string, 0, len(features))
	for _, feat := range features {
		names = append(names, feat.Name)
	}
	return " (it carries " + strings.Join(names, ", ") + ")"
}

// reaches reports whether a consumer named name, accepting on port and performed
// by object, may take this message: every part of the destination must hold, the
// ports always included, so port-routed and addressed traffic stay apart. A
// behavior no object performs has no identity to compare, so a message naming
// the receiver it is neither excludes it nor is excluded by it.
func (m Message) reaches(name, port string, object int64) bool {
	if m.Port != port {
		return false
	}
	switch m.Delivery {
	case deliverPort, deliverObject:
		return m.Object == object
	case deliverPortReceiver:
		return m.Target == name && m.Object == object
	case deliverReceiver:
		return m.Target == name && (m.Object == object || m.Object == 0 || object == 0)
	case deliverEvent:
		return false
	}
	return true
}

// objectID is the identity of an object, 0 for none.
func objectID(inst *Instance) int64 {
	if inst == nil {
		return 0
	}
	return inst.ID
}

// messageReaches reports whether a consumer named name, accepting on port and
// performed by self, may take message m: by the destination as written, or by
// the identity of the port object it reached — a port a binding connector
// joins to another is that other port, whichever object's feature names it.
// Resolving the consumer's port may materialize it, which can fail.
func (ctx *Context) messageReaches(m Message, name, port string, self *Instance) (bool, error) {
	if m.reaches(name, port, objectID(self)) {
		return true, nil
	}
	if m.PortID == 0 || port == "" {
		return false, nil
	}
	portID, err := ctx.portInstanceID(self, port)
	if err != nil {
		return false, err
	}
	if m.PortID != portID {
		return false, nil
	}
	switch m.Delivery {
	case deliverPort:
		return true, nil
	case deliverPortReceiver:
		return m.Target == name, nil
	}
	return false, nil
}

// portInstanceID is the identity of the port object a dotted port path of
// holder names, materializing it; 0 where the path names no port object.
func (ctx *Context) portInstanceID(holder *Instance, port string) (int64, error) {
	if holder == nil || port == "" {
		return 0, nil
	}
	current := holder
	segments := strings.Split(port, ".")
	for i, segment := range segments {
		fv, held := current.FeatureValues[segment]
		if !held || (i == len(segments)-1 && !isPortFeature(fv.Feature)) {
			return 0, nil
		}
		next, ok, err := ctx.fvObject(current, segment)
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, nil
		}
		current = next
	}
	return current.ID, nil
}

// postVia routes a message out of a sending port: every port joined to it that
// can receive the message gets a copy, which is the ends whose flow features
// carry inward after conjugation. The behavior's own connections are read as
// written (ends it binds through ec); the port holder's under the path re-rooted
// there, where an addressed receiver is a node of that holder. A send that
// reaches none of them is delivered nowhere, which is a typed error rather than
// a message quietly dropped.
func (ctx *Context) postVia(ec *EvalContext, conns []lower.Connection, msg Message, send lower.Send, receivers []*Instance, self *Instance, behavior *symbols.Symbol) error {
	routed, holder, err := ec.viaSender(send, self)
	if err != nil {
		return err
	}
	if send.Receiver != "" && send.Scope != nil && !ctx.sendsOwnPort(routed, holder, holder != self) {
		return &unknownSendPortError{Port: send.Target, Receiver: send.Receiver}
	}
	receiver, receiverObjects, err := ctx.sendReceiver(ec, send, routed, holder, receivers)
	if err != nil {
		return err
	}
	deliveries, own, err := ctx.viaRoutes(ec, conns, viaPath{send, routed, holder}, self, msg, receiver)
	if err != nil {
		return err
	}
	// A connection joins two objects, so each copy is held to the identity of the
	// object whose port the end resolved to rather than to the sender's. Two
	// destinations naming one port object (through a binding) get one copy.
	// Every destination is resolved before any copy is queued, so a failure
	// leaves nothing behind.
	copies, err := ctx.deliveryCopies(deliveries, own, holder, self, receiver, receiverObjects, msg)
	if err != nil {
		return err
	}
	if receiverObjects != nil && len(copies) == 0 {
		return &unreachableSendReceiverError{Port: send.Target, Receiver: exprText(treeOf(ec.exprs, send.ReceiverExprID))}
	}
	var performance int64
	if ec != nil {
		performance = objectID(ec.occurrence)
	}
	port, err := ctx.portInstanceID(holder, routed.Target)
	if err != nil {
		return err
	}
	for _, c := range copies {
		c.msg.SenderPerformance, c.msg.SenderPort = performance, port
		if err := ctx.postFrom(c.msg, c.from, behavior); err != nil {
			return err
		}
	}
	return nil
}

// viaRoutes gathers the deliveries a `via` send reaches: the sender's own
// connections, then the holder's performer connections and owner crossings. own
// is how many of the first are the sender's, for the sender each copy leaves.
// viaPath is the way out of a `via` send: the send as written, the same send
// re-rooted at the holder of its port, and that holder.
type viaPath struct {
	send, routed lower.Send
	holder       *Instance
}

func (ctx *Context) viaRoutes(ec *EvalContext, conns []lower.Connection, path viaPath, self *Instance, msg Message, receiver string) ([]ownerDelivery, int, error) {
	send, routed, holder := path.send, path.routed, path.holder
	typed := receiver != ""
	own, outbound, typeMismatch, err := ctx.connectedDeliveries(
		ec, ctx.realizedConnections(ec, conns, self, ctx.joiningSend(send)), self, send, msg, typed,
	)
	if err != nil {
		return nil, 0, err
	}
	performer := ctx.realizedConnections(nil, ctx.performerConnections(holder, send.Scope), holder, ctx.joiningSend(routed))
	receiving, held, heldMismatch, err := ctx.connectedDeliveries(
		nil, performer, holder, routed, msg, typed,
	)
	if err != nil {
		return nil, 0, err
	}
	crossing, crossMismatch, err := ctx.ownerDeliveries(holder, routed, msg, typed)
	if err != nil {
		return nil, 0, err
	}
	typeMismatch = typeMismatch || heldMismatch || crossMismatch
	outbound = appendUnseen(outbound, held...)
	if len(own) == 0 && len(receiving) == 0 && len(crossing) == 0 {
		if typeMismatch && receiver != "" {
			return nil, 0, &sendPortTypeMismatchError{
				Port: send.Target, Receiver: receiver, SignalType: msg.SignalType,
			}
		}
		return nil, 0, &unroutableSendError{Port: send.Target, Outbound: outbound}
	}
	return slices.Concat(own, receiving, crossing), len(own), nil
}

// sendReceiver resolves a `via` send's receiver: the node name deliveries target,
// or the objects a `to` expression evaluated to, deliveries then held to those
// objects rather than to a node's name.
func (ctx *Context) sendReceiver(ec *EvalContext, send, routed lower.Send, holder *Instance, receivers []*Instance) (string, map[int64]bool, error) {
	receiver := send.Receiver
	if receiver == "" {
		if receivers != nil {
			return "", objectSet(receivers), nil
		}
		return "", nil, nil
	}
	separator := "::"
	if send.ReceiverPath {
		separator = "."
	}
	segments := strings.Split(receiver, separator)
	objects, err := ec.routedReceiverObjects(send, holder, segments, len(segments) > 1)
	if err != nil {
		return "", nil, err
	}
	if objects != nil {
		return "", objects, nil
	}
	receiverSend := routed
	receiverSend.Target = send.Receiver
	receiverSend.TargetPath = send.ReceiverPath
	receiverSend.IsVia = false
	addr, err := ctx.resolveRoutedReceiver(receiverSend, holder)
	if err != nil || (addr.Object != 0 && addr.Object != objectID(holder)) {
		return "", nil, &unreachableSendReceiverError{Port: send.Target, Receiver: send.Receiver}
	}
	return addr.Name, nil, nil
}

// postedCopy is one message queued against a delivery, from the sender it
// leaves: self for the sender's own connections, holder for the rest.
type postedCopy struct {
	msg  Message
	from *Instance
}

// deliveryCopies makes one copy of msg per unseen delivery; a port object two
// destinations share (through a binding) gets one copy. Every destination is
// resolved before any copy is queued, so a failure leaves nothing behind.
func (ctx *Context) deliveryCopies(deliveries []ownerDelivery, own int, holder, self *Instance, receiver string, receiverObjects map[int64]bool, msg Message) ([]postedCopy, error) {
	posted := map[ownerDelivery]bool{}
	postedPorts := map[int64]bool{}
	var copies []postedCopy
	from := self
	for i, delivery := range deliveries {
		if i == own {
			from = holder
		}
		if receiverObjects != nil && !receiverObjects[delivery.object] {
			continue
		}
		if posted[delivery] {
			continue
		}
		posted[delivery] = true
		copied, ok, err := ctx.portCopy(delivery, receiver, msg, postedPorts)
		if err != nil {
			return nil, err
		}
		if ok {
			copies = append(copies, postedCopy{copied, from})
		}
	}
	return copies, nil
}

// portCopy makes delivery's copy of msg; a port object another delivery already
// copied to (through a binding) is skipped, reported by ok false.
func (ctx *Context) portCopy(delivery ownerDelivery, receiver string, msg Message, postedPorts map[int64]bool) (Message, bool, error) {
	portID, err := ctx.portInstanceID(ctx.instances[delivery.object], delivery.port)
	if err != nil {
		return Message{}, false, err
	}
	if portID != 0 {
		if postedPorts[portID] {
			return Message{}, false, nil
		}
		postedPorts[portID] = true
	}
	copied := msg
	copied.Target = receiver
	copied.Port = delivery.port
	copied.Object = delivery.object
	copied.PortID = portID
	copied.Delivery = deliverPort
	if receiver != "" {
		copied.Delivery = deliverPortReceiver
	}
	return copied, true, nil
}

// sendsOwnPort reports whether a send's port is the sender's own: a port of the
// object the path was re-rooted to, or else one the sending behavior declares.
func (ctx *Context) sendsOwnPort(send lower.Send, holder *Instance, rerooted bool) bool {
	if rerooted {
		for _, of := range ctx.FeaturesOfObject(holder) {
			if of.Name == send.Target && isPortFeature(of.Feature) {
				return true
			}
		}
		return false
	}
	sym, ok := ctx.portSymbol(send.Scope, send.Target)
	return ok && sym != nil && sym.Kind == symbols.SymbolPortUsage &&
		ctx.ownPortPath(send.Scope, strings.Split(send.Target, "."))
}

// appendUnseen appends the ends of more that out does not already list.
func appendUnseen(out []string, more ...string) []string {
	seen := make(map[string]bool, len(out))
	for _, end := range out {
		seen[end] = true
	}
	for _, end := range more {
		if !seen[end] {
			seen[end] = true
			out = append(out, end)
		}
	}
	return out
}

// resolveRoutedReceiver requires the named receiver to be an action or state
// reachable on the sending object before it can accept the routed message.
func (ctx *Context) resolveRoutedReceiver(send lower.Send, self *Instance) (messageAddress, error) {
	separator := "::"
	if send.TargetPath {
		separator = "."
	}
	segments := strings.Split(send.Target, separator)
	if !ctx.routedReceiverExists(send.Scope, segments, len(segments) > 1, self) {
		return messageAddress{}, fmt.Errorf("receiver %q is unresolved", send.Target)
	}
	addrs, err := ctx.resolveAddresses(send, self)
	if err != nil {
		return messageAddress{}, err
	}
	// A routed receiver is a node of the sending object, so of the addresses
	// resolved the one held to that object — or to none — is the receiver's.
	for _, addr := range addrs {
		if addr.Delivery == deliverReceiver && (addr.Object == 0 || addr.Object == objectID(self)) {
			return addr, nil
		}
	}
	for _, addr := range addrs {
		if addr.Delivery == deliverReceiver {
			return addr, nil
		}
	}
	return messageAddress{}, fmt.Errorf("receiver %q is not a receiving node", send.Target)
}

// routedReceiverExists prefers a directly declared receiving node over inherited
// feature names, then checks behavior features of the object being addressed.
func (ctx *Context) routedReceiverExists(scope *symbols.Scope, segments []string, path bool, self *Instance) bool {
	if len(segments) == 0 || segments[0] == "" {
		return false
	}
	if path {
		sym, ok := ctx.pathSymbol(scope, segments)
		return ok && isRoutedReceiverSymbol(sym)
	}
	name := segments[0]
	for current := scope; current != nil; {
		for _, sym := range symbols.PreferDeclared(current.LookupLocalAll(name)) {
			if isRoutedReceiverSymbol(sym) {
				return true
			}
		}
		parent := current.Parent()
		if parent == nil || !isRoutedReceiverSymbol(parent.Owner()) {
			break
		}
		current = parent
	}
	if self == nil {
		return false
	}
	for _, of := range ctx.FeaturesOfObject(self) {
		if of.Name == name && isRoutedReceiverSymbol(of.Feature.Symbol) {
			return true
		}
	}
	return false
}

// isRoutedReceiverSymbol accepts only actions and states as routed receivers,
// leaving other named members out of receiver address resolution.
func isRoutedReceiverSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolActionDef, symbols.SymbolStateDef, symbols.SymbolStateUsage:
		return true
	default:
		return sym.Kind.IsActionUsage()
	}
}

// messageAddress is where an addressed send delivers: what the address resolved
// to, and the object, port or receiving node naming it. Only the constructors
// below build one, so no address can name a destination in part.
type messageAddress struct {
	Delivery DeliveryKind
	Name     string
	Port     string
	Object   int64
}

// portAddress is a port of an object, refused where no port was resolved.
func portAddress(port string, object int64) (messageAddress, bool) {
	if port == "" {
		return messageAddress{}, false
	}
	return messageAddress{Delivery: deliverPort, Port: port, Object: object}, true
}

// receiverAddress is a receiving node of an object, refused where it is unnamed.
func receiverAddress(name string, object int64) (messageAddress, bool) {
	if name == "" {
		return messageAddress{}, false
	}
	return messageAddress{Delivery: deliverReceiver, Name: name, Object: object}, true
}

// objectAddress is an object itself, refused where no object was reached: a
// destination confined to object 0 would confine the message to nothing.
func objectAddress(object int64) (messageAddress, bool) {
	if object == 0 {
		return messageAddress{}, false
	}
	return messageAddress{Delivery: deliverObject, Object: object}, true
}

// postTo delivers an addressed send to every object its target resolves to,
// one copy per address, each held to that object's own identity.
func (ctx *Context) postTo(msg Message, send lower.Send, self *Instance, behavior *symbols.Symbol) error {
	addrs, err := ctx.resolveAddresses(send, self)
	if err != nil {
		return err
	}
	return ctx.postAt(msg, addrs, self, behavior)
}

// postAt delivers one copy of msg to each address, held to its object's identity.
func (ctx *Context) postAt(msg Message, addrs []messageAddress, self *Instance, behavior *symbols.Symbol) error {
	var err error
	copies := make([]Message, 0, len(addrs))
	for _, addr := range addrs {
		copied := msg
		copied.Target, copied.Port, copied.Object = addr.Name, addr.Port, addr.Object
		copied.Delivery = addr.Delivery
		if addr.Delivery == deliverPort {
			copied.PortID, err = ctx.portInstanceID(ctx.instances[addr.Object], addr.Port)
			if err != nil {
				return err
			}
		}
		copies = append(copies, copied)
	}
	for _, copied := range copies {
		if err := ctx.postFrom(copied, self, behavior); err != nil {
			return err
		}
	}
	return nil
}

// resolveAddresses answers what a `send m to t` addressed: the objects t
// belongs to and the port path within them, resolved through the instance
// graph — several where the target reaches through a multi-valued feature. A
// chain the graph does not reach is a port of the sender itself, and
// unroutable if it is neither; a name reaching neither is the receiving node
// of that name.
func (ctx *Context) resolveAddresses(send lower.Send, self *Instance) ([]messageAddress, error) {
	if send.Target == "" {
		// A send addressing no one is for the sending object, or for whoever accepts
		// it where no object sent it.
		if addr, ok := objectAddress(objectID(self)); ok {
			return []messageAddress{addr}, nil
		}
		return []messageAddress{{Delivery: deliverAnyone}}, nil
	}
	if !send.TargetPath {
		return ctx.namedAddresses(send, self)
	}
	segments := strings.Split(send.Target, ".")
	addrs, err := ctx.featureAddresses(send.Scope, self, segments)
	if err != nil {
		return nil, err
	}
	if len(addrs) > 0 {
		return addrs, nil
	}
	if sym, ok := ctx.portSymbol(send.Scope, send.Target); ok &&
		sym.Kind == symbols.SymbolPortUsage && ctx.ownPortPath(send.Scope, segments) {
		if addr, ok := portAddress(send.Target, objectID(self)); ok {
			return []messageAddress{addr}, nil
		}
	}
	return nil, &unroutableSendError{Port: send.Target, Address: true}
}

// namedAddresses resolves a target named rather than chained (`R`, `P::R`): an
// unqualified name is a feature, port or receiving node of the sending object,
// and a qualified one is the element its path names, never a same-named element
// of the sender.
func (ctx *Context) namedAddresses(send lower.Send, self *Instance) ([]messageAddress, error) {
	segments := strings.Split(send.Target, "::")
	name := segments[len(segments)-1]
	if len(segments) > 1 {
		return ctx.qualifiedAddresses(send, self, segments)
	}
	addrs, err := ctx.featureAddresses(send.Scope, self, segments)
	if err != nil {
		return nil, err
	}
	if len(addrs) > 0 {
		return addrs, nil
	}
	if sym, resolved := ctx.pathSymbol(send.Scope, segments); resolved &&
		sym.Kind == symbols.SymbolPortUsage {
		if addr, built := portAddress(name, objectID(self)); built {
			return []messageAddress{addr}, nil
		}
		return nil, &unroutableSendError{Port: send.Target, Address: true}
	}
	if addr, built := receiverAddress(name, objectID(self)); built {
		return []messageAddress{addr}, nil
	}
	return nil, &unroutableSendError{Port: send.Target, Address: true}
}

// qualifiedAddresses resolves a target naming a namespace path (`alpha::reader`,
// `P::Driver`) to the element that path names, never to a same-named feature of
// the sender: the qualifier chooses the object, so the address is the occurrence
// the path leads through, or unroutable where this run reaches none.
func (ctx *Context) qualifiedAddresses(send lower.Send, self *Instance, segments []string) ([]messageAddress, error) {
	addrs, err := ctx.featureAddresses(send.Scope, nil, segments)
	if err != nil {
		return nil, err
	}
	if len(addrs) > 0 {
		return addrs, nil
	}
	target, resolved := ctx.pathSymbol(send.Scope, segments)
	if !resolved {
		return nil, &unroutableSendError{Port: send.Target, Address: true}
	}
	name := segments[len(segments)-1]
	// A path leading through no occurrence names an element of the sending
	// behavior's own namespace, where its bare name is that same element:
	// `P::Node::Machine` is the sender's machine, `P::alpha::inPort` is alpha's.
	if local, ok := ctx.pathSymbol(send.Scope, []string{name}); ok && local == target {
		addrs, err := ctx.featureAddresses(send.Scope, self, []string{name})
		if err != nil {
			return nil, err
		}
		if len(addrs) > 0 {
			return addrs, nil
		}
		if target.Kind == symbols.SymbolPortUsage {
			if addr, built := portAddress(name, objectID(self)); built {
				return []messageAddress{addr}, nil
			}
		} else if addr, built := receiverAddress(name, objectID(self)); built {
			return []messageAddress{addr}, nil
		}
	}
	// A receiver no object owns has no identity of its own; a sender that has one
	// cannot address it by name without reaching its own same-named element.
	if self == nil && target.Kind != symbols.SymbolPortUsage {
		if addr, built := receiverAddress(name, 0); built {
			return []messageAddress{addr}, nil
		}
	}
	return nil, &unroutableSendError{Port: send.Target, Address: true}
}

// featureAddresses walks a target through the instance graph from the object
// its first segment belongs to. A segment held as a collection denotes every
// element it holds (KerML §7.3.4.6), so the walk carries a set of objects and
// the target resolves to one address per object reached, without duplicates.
// No address is reported where a segment names no feature, or one that is
// neither a port nor an occurrence to descend into. A failure to read an
// object of the graph is that failure, not a bad address.
func (ctx *Context) featureAddresses(scope *symbols.Scope, self *Instance, segments []string) ([]messageAddress, error) {
	owner, rest, ok, err := ctx.addressOwner(scope, self, segments)
	if err != nil || !ok {
		return nil, err
	}
	return ctx.addressesFrom([]*Instance{owner}, rest)
}

// addressesFrom walks rest through the instance graph from owners, one address
// per port, receiving behavior or object reached, without duplicates.
func (ctx *Context) addressesFrom(owners []*Instance, rest []string) ([]messageAddress, error) {
	var out []messageAddress
	seen := map[messageAddress]bool{}
	add := func(addr messageAddress, built bool) {
		if built && !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	for i, segment := range rest {
		var next []*Instance
		for _, owner := range owners {
			fv, held := owner.FeatureValues[segment]
			if !held {
				continue
			}
			if isPortFeature(fv.Feature) {
				add(portAddress(strings.Join(rest[i:], "."), owner.ID))
				continue
			}
			// A behavior of an object is a receiving node of it, addressed by name.
			if i == len(rest)-1 && isBehaviorFeature(fv.Feature) {
				add(receiverAddress(segment, owner.ID))
				continue
			}
			held2, err := ctx.fvObjects(owner, segment)
			if err != nil {
				return nil, err
			}
			next = append(next, held2...)
		}
		owners = next
		if len(owners) == 0 {
			return out, nil
		}
	}
	for _, owner := range owners {
		add(objectAddress(owner.ID))
	}
	return out, nil
}

// boundTargetAddresses resolves a target led by a binding of ec (a parameter, pin or
// local holding objects), walking further segments through them; false where none leads it.
func (ec *EvalContext) boundTargetAddresses(send lower.Send) ([]messageAddress, bool, error) {
	if send.IsVia || send.Target == "" || strings.Contains(send.Target, "::") {
		return nil, false, nil
	}
	segments := strings.Split(send.Target, ".")
	root := segments[0]
	if root == thisName {
		return nil, false, nil
	}
	value, bound, err := ec.Lookup(root)
	if err != nil {
		return nil, false, err
	}
	if !bound {
		return nil, false, nil
	}
	var owners []*Instance
	for _, held := range heldElements(value) {
		if held.Kind != ValInstance {
			return nil, true, &sendTargetValueError{Target: send.Target, Name: root, Value: FormatValue(value)}
		}
		if inst, ok := ec.ctx.instances[held.Instance]; ok {
			owners = append(owners, inst)
		}
	}
	if len(owners) == 0 {
		return nil, true, &sendTargetValueError{Target: send.Target, Name: root, Value: FormatValue(value)}
	}
	addrs, err := ec.ctx.addressesFrom(owners, segments[1:])
	if err != nil {
		return nil, true, err
	}
	if len(addrs) == 0 {
		return nil, true, &unroutableSendError{Port: send.Target, Address: true}
	}
	return addrs, true, nil
}

// addressOwner answers which object a target's leading segments belong to: the
// sending object, or one holding it, where the first names a feature of it, else the occurrence
// the shortest prefix names in the send's scope — a prefix rather than one name,
// since a namespace qualifies the occurrence in `P::alpha.inPort`.
func (ctx *Context) addressOwner(scope *symbols.Scope, self *Instance, segments []string) (*Instance, []string, bool, error) {
	// `this.…` reads from the sending object, the context occurrence of the send.
	if segments[0] == thisName && len(segments) > 1 && self != nil {
		return self, segments[1:], true, nil
	}
	// A name is a feature of the sending object, or of an object holding it: a
	// nested object addresses a sibling through the object they belong to.
	for up := self; up != nil; up = up.owner {
		if fv, held := up.FeatureValues[segments[0]]; held && ctx.namesFeature(scope, up, fv, segments[0]) {
			return up, segments, true, nil
		}
	}
	if scope == nil || ctx.model.resolver == nil {
		return nil, nil, false, nil
	}
	// A namespace performance as the whole target is a receiver addressed by name (its
	// messages reach whatever performs it); led through, it is the object the path walks.
	for n := 1; n <= len(segments); n++ {
		sym, ok := ctx.pathSymbol(scope, segments[:n])
		if !ok || !isOccurrenceUsage(sym) || !ctx.occursOnce(sym) || n == len(segments) && isPerformanceUsage(sym) {
			continue
		}
		if self != nil && self.Type == sym {
			return self, segments[n:], true, nil
		}
		// An optional usage denotes only what binds it; one nothing binds leads nowhere.
		if ctx.optionalValueless(sym) {
			denoted, err := ctx.denotedObjects(sym)
			if err != nil || len(denoted) != 1 {
				return nil, nil, false, err
			}
			return denoted[0], segments[n:], true, nil
		}
		// A target that names an object this run cannot build fails as that, rather
		// than being reported as an address naming nothing.
		inst, err := ctx.occurrenceOf(sym)
		if err != nil {
			return nil, nil, false, err
		}
		return inst, segments[n:], true, nil
	}
	return nil, nil, false, nil
}

// namesFeature reports whether a feature value of the sending object is what a name in
// the send's scope denotes: a nearer declaration, such as a node of the sending
// behavior, shadows the object's feature as name resolution has it. A redefined
// name reads the redefining feature's value, so it is what the name denotes too.
func (ctx *Context) namesFeature(scope *symbols.Scope, self *Instance, fv *FeatureValue, name string) bool {
	sym, ok := ctx.pathSymbol(scope, []string{name})
	if !ok || (fv.Feature != nil && fv.Feature.Symbol == sym) {
		return true
	}
	for _, of := range ctx.FeaturesOfObject(self) {
		if of.Feature.Symbol == sym {
			return true
		}
	}
	for _, typ := range self.types() {
		for _, feat := range ctx.FeaturesOf(typ) {
			if feat.Name == name && feat.Symbol == sym {
				return true
			}
		}
		// A connector inherited from a general type names the feature it declared
		// there; on this object that name denotes the redefining feature.
		if denoted, ok := ctx.denotedFeature(typ, sym); ok && denoted == name {
			return true
		}
	}
	return false
}

// ownPortPath reports whether a port path names a port of the sending behavior
// itself. A path led by a namespace or by an occurrence names a port of another
// object, which is unroutable where the instance graph did not reach it.
func (ctx *Context) ownPortPath(scope *symbols.Scope, segments []string) bool {
	sym, ok := ctx.pathSymbol(scope, segments[:1])
	if !ok || isOccurrenceUsage(sym) {
		return false
	}
	return sym.Kind != symbols.SymbolPackage && sym.Kind != symbols.SymbolNamespace
}

// fvObject reads the object a feature of inst holds as its scalar value,
// materializing it, and reports whether the feature holds one at all. A feature
// value that cannot be read is that failure rather than a feature holding no object.
func (ctx *Context) fvObject(inst *Instance, name string) (*Instance, bool, error) {
	fv, err := inst.GetFeatureValue(ctx, name)
	if err != nil {
		return nil, false, err
	}
	if fv == nil || fv.Value.Kind != ValInstance {
		return nil, false, nil
	}
	held, ok := ctx.instances[fv.Value.Instance]
	return held, ok, nil
}

// fvObjects reads every object a feature of inst holds, materializing it: the
// one its scalar value names, or each element of its collection in order.
func (ctx *Context) fvObjects(inst *Instance, name string) ([]*Instance, error) {
	fv, err := inst.GetFeatureValue(ctx, name)
	if err != nil || fv == nil {
		return nil, err
	}
	var out []*Instance
	for _, v := range heldElements(fv.HeldValue()) {
		if v.Kind != ValInstance {
			continue
		}
		if held, ok := ctx.instances[v.Instance]; ok {
			out = append(out, held)
		}
	}
	return out, nil
}

// heldElements flattens a held value to the values it holds: the elements of a
// collection, or the value itself.
func heldElements(v Value) []Value {
	switch v.Kind {
	case ValSequence:
		if v.Sequence() == nil {
			return nil
		}
		return v.Sequence().Elements()
	case ValSet:
		if v.Set() == nil {
			return nil
		}
		return v.Set().Elements()
	}
	return []Value{v}
}

// isPortFeature reports whether a feature is a port, where an address stops: the
// rest of its path is the port path within the object.
func isPortFeature(feature *EffectiveFeature) bool {
	return feature != nil && feature.Symbol != nil && feature.Symbol.Kind == symbols.SymbolPortUsage
}

// isBehaviorFeature reports whether a feature is a behavior an object performs,
// which receives by name rather than being an object of its own.
func isBehaviorFeature(feature *EffectiveFeature) bool {
	return feature != nil && isBehaviorSymbol(feature.Symbol)
}

// isBehaviorSymbol reports whether sym declares a behavior an object performs.
func isBehaviorSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	return sym.Kind.IsActionUsage() || sym.Kind == symbols.SymbolStateUsage
}

// isBehaviorType reports whether sym is a behavior, whose objects are its
// performances: an action or state, as a definition or a usage.
func isBehaviorType(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolActionDef, symbols.SymbolStateDef, symbols.SymbolStateUsage:
		return true
	}
	return sym.Kind.IsActionUsage()
}

// isPerformanceEvent reports an `event occurrence` a behavior declares: it occurs
// in each performance of the behavior rather than being an object of its own.
func isPerformanceEvent(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolOccurrenceUsage || sym.OwnerScope == nil {
		return false
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || !usage.IsEvent {
		return false
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil {
		return false
	}
	switch owner.Kind {
	case symbols.SymbolActionDef, symbols.SymbolStateDef:
		return true
	}
	return isBehaviorSymbol(owner)
}

// denoteSender makes the occurrence of a run no object performs, which is the `this`
// its sends default their sender to (SysML v2 §8.4.13.5); an object's run sends from the object.
func (ec *EvalContext) denoteSender(self *Instance) error {
	if ec == nil || self != nil || ec.occurrence != nil || ec.thisOccurrence == nil {
		return nil
	}
	occurrence, err := ec.thisOccurrence()
	ec.occurrence = occurrence
	return err
}

// send builds and posts the message a send statement describes; a send that
// cannot deliver leaves nothing its payload or receiver expression created
// behind, while whatever posting itself materialized survives.
func (ctx *Context) send(ec *EvalContext, scope *symbols.Scope, conns []lower.Connection, s lower.Send, self *Instance, behavior *symbols.Symbol) error {
	mark, attached := len(ctx.created), len(ctx.objectBehaviors)
	msg, err := ec.buildMessage(scope, s)
	if err != nil {
		ctx.abandonCreationSince(mark, attached)
		return err
	}
	msg.dependence = ctx.standingOf(ctx.model.footprintOf(ec.exprs, s.MessageID, scope), true)
	receivers, err := ec.valuedReceivers(s)
	if err != nil {
		ctx.abandonCreationSince(mark, attached)
		return err
	}
	built, started := len(ctx.created), len(ctx.objectBehaviors)
	if err := ec.denoteSender(self); err != nil {
		ctx.abandonCreationBetween(mark, built, attached, started)
		return err
	}
	if err := ctx.postFor(ec, conns, msg, s, receivers, self, behavior); err != nil {
		ctx.abandonCreationBetween(mark, built, attached, started)
		return err
	}
	return nil
}

// valuedReceivers evaluates the bare receiver expression of a send — its `to`
// clause that is no name or path — to the objects it denotes, nil where the
// send carries none.
func (ec *EvalContext) valuedReceivers(s lower.Send) ([]*Instance, error) {
	switch {
	case !s.IsVia && s.Target == "" && s.Addressed():
		return ec.receiverObjects(s.TargetExprID)
	case s.IsVia && s.Receiver == "" && s.Routed():
		return ec.receiverObjects(s.ReceiverExprID)
	}
	return nil, nil
}

// postFor posts a message as its send addressed it: to the objects a target
// bound in ec or valued by its receiver expression holds, else as post routes it.
// receivers is what valuedReceivers evaluated, nil where the send carried none.
func (ctx *Context) postFor(ec *EvalContext, conns []lower.Connection, msg Message, s lower.Send, receivers []*Instance, self *Instance, behavior *symbols.Symbol) error {
	if ec != nil && msg.SenderPerformance == 0 {
		msg.SenderPerformance = objectID(ec.occurrence)
	}
	if addrs, bound, err := ec.boundTargetAddresses(s); bound {
		if err != nil {
			return err
		}
		return ctx.postAt(msg, addrs, self, behavior)
	}
	if receivers != nil && !s.IsVia {
		addrs, err := ctx.addressesFrom(receivers, nil)
		if err != nil {
			return err
		}
		return ctx.postAt(msg, addrs, self, behavior)
	}
	return ctx.post(ec, conns, msg, s, receivers, self, behavior)
}

// receiverObjects evaluates node to the objects it yields: every element it
// holds must be a live object of this run, else the send's target is no object
// to address — the error names the expression and what it held.
func (ec *EvalContext) receiverObjects(id program.ExprID) ([]*Instance, error) {
	text := exprText(treeOf(ec.exprs, id))
	value, err := ec.evalPayload(id)
	if err != nil {
		return nil, err
	}
	var out []*Instance
	for _, held := range heldElements(value) {
		id, isObject := held.Object()
		inst, ok := ec.ctx.instances[id]
		if !isObject || !ok {
			return nil, &sendReceiverValueError{Receiver: text, Value: FormatValue(value)}
		}
		if err := ec.ctx.checkNotDestroyed(inst); err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	if len(out) == 0 {
		return nil, &sendReceiverValueError{Receiver: text, Value: FormatValue(value)}
	}
	return out, nil
}

// routedReceiverObjects evaluates a routed send's `to` to the objects it
// yields where its name is no receiving node of the holder, nil then — an
// unresolved reference included, which the caller reports as unreachable.
func (ec *EvalContext) routedReceiverObjects(send lower.Send, holder *Instance, segments []string, path bool) (map[int64]bool, error) {
	if !send.Routed() || ec.ctx.routedReceiverExists(send.Scope, segments, path, holder) {
		return nil, nil
	}
	objects, err := ec.receiverObjects(send.ReceiverExprID)
	if err != nil {
		if errors.Is(err, ErrUnresolvedReference) {
			return nil, nil
		}
		return nil, err
	}
	return objectSet(objects), nil
}

// objectSet maps the objects a receiver expression yielded by identity.
func objectSet(objects []*Instance) map[int64]bool {
	out := make(map[int64]bool, len(objects))
	for _, inst := range objects {
		out[inst.ID] = true
	}
	return out
}

// exprText renders an expression a send diagnostic names: a name or chain as
// written, and other forms by their shape since no printer renders them.
func exprText(node ast.Node) string {
	switch n := node.(type) {
	case nil:
		return ""
	case *ast.FeatureReference, *ast.QualifiedName, *ast.FeatureChainExpr:
		return targetText(node)
	case *ast.IndexExpr:
		open, closing := "#(", ")"
		if n.Bracket {
			open, closing = "[", "]"
		}
		return exprText(n.Operand) + open + exprText(n.Index) + closing
	case *ast.ConstructorExpr:
		return "new " + ast.QualifiedText(n.Type)
	case *ast.InvocationExpr:
		return ast.QualifiedText(n.Type) + "()"
	case *ast.SequenceExpr:
		elements := make([]string, 0, len(n.Elements))
		for _, element := range n.Elements {
			elements = append(elements, exprText(element))
		}
		return "(" + strings.Join(elements, ", ") + ")"
	case *ast.OperatorExpr:
		if len(n.Operands) == 1 {
			return n.Operator.String() + exprText(n.Operands[0])
		}
		operands := make([]string, 0, len(n.Operands))
		for _, operand := range n.Operands {
			operands = append(operands, exprText(operand))
		}
		return strings.Join(operands, " "+n.Operator.String()+" ")
	case *ast.LiteralInteger:
		return n.Value
	case *ast.LiteralReal:
		return n.Value
	case *ast.LiteralString:
		return n.Value
	case *ast.LiteralBool:
		if n.Value {
			return "true"
		}
		return "false"
	}
	return "the receiver expression"
}

// post delivers a built message the way the send addressed it: routed through
// the connections of the sending port, or straight onto the bus. self is the
// object performing the behavior that sent it, nil for a behavior no object
// performs; behavior is that behavior, which the trace names; ec holds the
// behavior's bindings, nil where it has none.
func (ctx *Context) post(ec *EvalContext, conns []lower.Connection, msg Message, send lower.Send, receivers []*Instance, self *Instance, behavior *symbols.Symbol) error {
	if send.IsVia {
		return ctx.postVia(ec, conns, msg, send, receivers, self, behavior)
	}
	return ctx.postTo(msg, send, self, behavior)
}

// carriesEvent reports whether m was sent from the event feature an accept
// subsets (`accept :> left.alert`), as evaluated in ec: the same declaration
// once it resolves, so a typed message of a same-named type never satisfies it,
// and the same occurrence where the message holds one, so a sibling part's event
// or an accept path evaluating to none never does; by name where it does not resolve.
func (ec *EvalContext) carriesEvent(m Message, table *lower.ExprTable, subsets, holder program.ExprID) bool {
	path := table.Entry(subsets).FeaturePath()
	if path == "" {
		return true
	}
	ec.ctx.notePollReadsData()
	want, ok := ec.ctx.featureSymbol(ec.scope, path)
	if !ok {
		name := lastSegment(path)
		return name == m.EventName || name == m.SignalType
	}
	if m.Event == nil || want != m.Event {
		return false
	}
	if m.EventObject == 0 {
		return true
	}
	occurrence, ok := ec.eventOccurrence(table, subsets, holder, want)
	return ok && occurrence == m.EventObject
}

// eventOccurrence is the occurrence an accept's event path names in ec: what the
// feature holds, the object performing a behavioral feature (`left.alert`, `alert`),
// or the performance an event of a behavior occurs in (`fall.touchdown`).
func (ec *EvalContext) eventOccurrence(table *lower.ExprTable, subsets, holder program.ExprID, event *symbols.Symbol) (int64, bool) {
	if isBehaviorSymbol(event) || isPerformanceEvent(event) {
		if holder == 0 {
			return objectID(ec.self), ec.self != nil
		}
		subsets = holder
	}
	x, err := ec.loweredID(table, subsets)
	if err != nil {
		return 0, false
	}
	value, err := ec.eval(x)
	if err != nil || value.Kind != ValInstance {
		return 0, false
	}
	return value.Instance, true
}

// lastSegment is the feature a dotted path ends at.
func lastSegment(path string) string {
	return path[strings.LastIndex(path, ".")+1:]
}

// featureSymbol resolves a dotted feature path written in scope to the feature
// it names, through an alias.
func (ctx *Context) featureSymbol(scope *symbols.Scope, path string) (*symbols.Symbol, bool) {
	segments := strings.Split(path, ".")
	if ctx.model.resolver == nil || (ctx.model.semantics == nil && len(segments) > 1) {
		return nil, false
	}
	sym, ok := ctx.pathSymbol(scope, segments)
	if !ok {
		return nil, false
	}
	return ctx.model.resolver.AliasedElement(sym), true
}

// messageMatches reports whether a message satisfies an accept whose parameter
// is typed as want, written in scope: the message's type must conform to the
// definition want resolves to, so a subtype message satisfies a supertype
// accept and same-named definitions of different packages stay apart; a message
// of several types satisfies it by any of them. Where
// either side resolves to no symbol, the written names are compared instead.
func (ctx *Context) messageMatches(m Message, want lower.TypeName, scope *symbols.Scope) bool {
	if !want.Named() {
		return true
	}
	if ctx.model.semantics != nil {
		if signal := ctx.messageSignal(m, scope); signal != nil {
			if wantSym := ctx.triggerType(scope, want); wantSym != nil {
				return ctx.signalConforms(signal, wantSym) ||
					slices.ContainsFunc(m.Signals, func(further *symbols.Symbol) bool { return ctx.signalConforms(further, wantSym) })
			}
		}
	}
	return m.SignalType == want.Last()
}

// messageSignal is the definition a message's type is known as to an accept
// written in scope: the one its send resolved, or, for a message left for the
// accept to type, the signal definition its name denotes in that scope; nil
// where the type is a name alone.
func (ctx *Context) messageSignal(m Message, scope *symbols.Scope) *symbols.Symbol {
	if m.Signal != nil || !m.TypedByAccept {
		return m.Signal
	}
	if sym := ctx.resolveTypeRef(scope, ast.QualifiedNameOf(strings.Split(m.SignalType, "::")...)); IsSignalDefinition(sym) {
		return sym
	}
	return nil
}

// triggerTypeKey is a type name as one record writes it in one scope, the name told
// by its first segment's place (lower.TypeName); the model fixes what it denotes.
type triggerTypeKey struct {
	scope *symbols.Scope
	name  *lower.NamePart
}

// triggerTypeRef is the reference a record's type name resolves as and, once
// resolved outside a binding, the definition it denotes.
type triggerTypeRef struct {
	ref      *ast.QualifiedName
	sym      *symbols.Symbol
	resolved bool
}

// signalMatchKey is a message's signal against the definition an accept names.
type signalMatchKey struct {
	signal, want *symbols.Symbol
}

// triggerType is resolveTypeRef of the name memoized on the model; a binding under way
// resolves afresh so that what it read is noted for it. The name resolves as one
// reference per record, the resolver remembering a reference by the node it is.
func (ctx *Context) triggerType(scope *symbols.Scope, want lower.TypeName) *symbols.Symbol {
	if !want.Named() {
		return nil
	}
	key := triggerTypeKey{scope: scope, name: &want.Parts[0]}
	entry := ctx.model.triggerTypes[key]
	if entry == nil {
		entry = &triggerTypeRef{ref: want.Reference()}
		ctx.model.triggerTypes[key] = entry
	}
	if ctx.recordingReads() {
		return ctx.resolveTypeRef(scope, entry.ref)
	}
	if !entry.resolved {
		entry.sym, entry.resolved = ctx.resolveTypeRef(scope, entry.ref), true
	}
	return entry.sym
}

// signalConforms is conforms memoized on the model, as triggerType is.
func (ctx *Context) signalConforms(signal, want *symbols.Symbol) bool {
	if ctx.recordingReads() {
		return ctx.conforms(signal, want)
	}
	if signal == want {
		return true
	}
	key := signalMatchKey{signal: signal, want: want}
	if matches, ok := ctx.model.signalMatches[key]; ok {
		return matches
	}
	matches := ctx.conforms(signal, want)
	ctx.model.signalMatches[key] = matches
	return matches
}

// buildMessage evaluates a send statement into a message.
//
// `send Ping to m` (a type) sends it with no payload; `send new Ping(3) to m`
// sends it carrying the arguments; any other expression's value is sent as `value`.
//
// A via send keeps a receiver target when one was stated; postVia fills in the
// reached port and final delivery kind.
//
// Names resolve in the send's declaring scope, which sees what a nested block
// imports; scope is the fallback where the lowered send records none.
func (e *EvalContext) buildMessage(scope *symbols.Scope, send lower.Send) (Message, error) {
	if send.Scope != nil {
		scope = send.Scope
	}
	target := send.Target
	if send.IsVia {
		target = send.Receiver
	}
	message := treeOf(e.exprs, send.MessageID)
	if sym, ok := e.namedType(scope, message); ok {
		return Message{SignalType: sym.Name, Signal: sym, Target: target, Payload: map[string]Value{}}, nil
	}
	if constructor, ok := message.(*ast.ConstructorExpr); ok {
		return e.buildConstructedMessage(scope, constructor, target)
	}

	// `send shutDown() to self` sends the invoked behavioral feature carrying its
	// arguments, never calling it; a calculation is called and its value sent.
	if invocation, ok := message.(*ast.InvocationExpr); ok {
		calls, err := e.invokesCalc(scope, invocation)
		if err != nil {
			return Message{}, err
		}
		if !calls {
			msg, err := e.buildInvokedMessage(scope, invocation, target)
			if err != nil {
				return Message{}, err
			}
			msg.Event, msg.EventName = e.sentFeature(scope, invocation.Type)
			if isBehaviorSymbol(msg.Event) {
				msg.EventObject = objectID(e.self)
			}
			return msg, nil
		}
	}

	value, err := e.evalPayload(send.MessageID)
	if err != nil {
		return Message{}, fmt.Errorf("eval send message: %w", err)
	}
	// A one-element sequence (a calc's bare result) is sent as the message it holds.
	value = soleElement(value)
	signalType := valueTypeName(value)
	var signal *symbols.Symbol
	if signalType == "" && value.Kind == ValInstance {
		signal = e.ctx.objectSignalSymbol(value.Instance)
		if signal != nil {
			signalType = signal.Name
		}
	}
	if signalType == "" {
		return Message{}, fmt.Errorf("send: message of kind %v has no signal type", value.Kind)
	}
	event, eventName := e.sentFeature(scope, message)
	msg := Message{
		SignalType: signalType,
		Signal:     signal,
		Event:      event,
		EventName:  eventName,
		Target:     target,
		Value:      &value,
	}
	if event != nil && value.Kind == ValInstance {
		msg.EventObject = value.Instance
	}
	return msg, nil
}

// sentFeature is the feature a send reads its message from (`send a.b via p`)
// and its written name; nil where unresolved, both empty for other messages.
func (e *EvalContext) sentFeature(scope *symbols.Scope, message ast.Node) (*symbols.Symbol, string) {
	path := lower.FeaturePath(message)
	if path == "" {
		return nil, ""
	}
	name := lastSegment(path)
	if scope == nil || e.ctx == nil {
		return nil, name
	}
	sym, ok := e.ctx.featureSymbol(scope, path)
	if !ok {
		return nil, name
	}
	return sym, name
}

// acceptedValue is the value an accept binds its payload name to: the single
// value the message carries, or an occurrence of its signal built from the
// arguments the send named, so `accept p : Ping` sees a Ping object either way.
// The occurrence is kept on the message: a guard evaluated during transition
// selection and the firing that follows read the same object.
func (ctx *Context) acceptedValue(msg *Message) (Value, error) {
	if msg.Value != nil {
		return *msg.Value, nil
	}
	if msg.Signal == nil {
		return Value{}, fmt.Errorf("%w: %s carries no single value to bind",
			ErrNoValue, orAnonymousSignal(msg.SignalType))
	}
	value, err := ctx.materializeAccepted(*msg)
	if err != nil {
		return Value{}, err
	}
	msg.Value = &value
	return value, nil
}

// acceptedValueAs is acceptedValue for the accept, typed as want in scope, that
// took the message: a message left for the accept to type (TypedByAccept) is
// typed by the definition its own name denotes there — a subtype the accept
// took by conformance stays that subtype — or, failing that, by the one want
// denotes, before its value is built; one naming no signal definition even
// there is bound as it is.
func (ctx *Context) acceptedValueAs(msg *Message, want lower.TypeName, scope *symbols.Scope) (Value, error) {
	if msg.TypedByAccept && msg.Signal == nil && msg.Value == nil {
		sym := ctx.messageSignal(*msg, scope)
		if sym == nil && want.Written() {
			if w := ctx.triggerType(scope, want); IsSignalDefinition(w) {
				sym = w
			}
		}
		if sym != nil {
			typed, err := ctx.SignalMessage(sym, msg.Payload, nil)
			if err != nil {
				return Value{}, err
			}
			msg.Signal, msg.Payload = typed.Signal, typed.Payload
		}
	}
	// The occurrence of a message of several types is built as the one the accept took it by.
	if msg.Value == nil && len(msg.Signals) > 0 && want.Written() && ctx.model.semantics != nil {
		if w := ctx.triggerType(scope, want); w != nil && !ctx.signalConforms(msg.Signal, w) {
			if i := slices.IndexFunc(msg.Signals, func(further *symbols.Symbol) bool { return ctx.signalConforms(further, w) }); i >= 0 {
				msg.Signals = slices.Clone(msg.Signals)
				msg.Signal, msg.Signals[i] = msg.Signals[i], msg.Signal
				msg.SignalType = msg.Signal.Name
			}
		}
	}
	return ctx.acceptedValue(msg)
}

// materializeAccepted builds the occurrence an accept binds a typed message as.
func (ctx *Context) materializeAccepted(msg Message) (Value, error) {
	value, err := ctx.materializeMessage(msg)
	if err != nil {
		return Value{}, fmt.Errorf("accepted %s: %w", msg.SignalType, err)
	}
	return value, nil
}

// materializeMessage builds the occurrence a typed message carries, leaving no
// instance behind when a payload entry names no feature of it, does not fit
// one, or two entries name one feature.
func (ctx *Context) materializeMessage(msg Message) (Value, error) {
	mark := len(ctx.created)
	inst, err := ctx.materialize(msg.Signal, 0, nil, "")
	if err != nil {
		ctx.abandonInstancesSince(mark)
		return Value{}, fmt.Errorf("materialize: %w", err)
	}
	names := make([]string, 0, len(msg.Payload))
	for name := range msg.Payload {
		names = append(names, name)
	}
	sort.Strings(names)
	written := make(map[*FeatureValue]string, len(names))
	for _, name := range names {
		fv, held := inst.FeatureValues[name]
		if !held {
			ctx.abandonInstancesSince(mark)
			return Value{}, fmt.Errorf("%q names no feature it carries", name)
		}
		if fv != nil {
			if earlier, twice := written[fv]; twice {
				ctx.abandonInstancesSince(mark)
				return Value{}, fmt.Errorf("%s and %s are one feature, bound twice", earlier, name)
			}
			written[fv] = name
		}
		if err := inst.BindFeatureValue(ctx, name, msg.Payload[name]); err != nil {
			ctx.abandonInstancesSince(mark)
			return Value{}, err
		}
	}
	return Value{Kind: ValInstance, Instance: inst.ID}, nil
}

// invokesCalc reports whether an invocation calls a calculation — the declaration
// evaluating it would select — rather than naming a signal to send.
func (e *EvalContext) invokesCalc(scope *symbols.Scope, invocation *ast.InvocationExpr) (bool, error) {
	if invocation.Type == nil {
		return false, nil
	}
	if e.ctx == nil || e.ctx.model.resolver == nil || e.ctx.model.semantics == nil || scope == nil {
		return false, nil
	}
	sel, err := e.ctx.selectInvocation(scope, invocation, semantics.PerformsBehavior)
	if err != nil {
		return false, err
	}
	return e.ctx.model.semantics.CallsCalc(sel), nil
}

// buildInvokedMessage builds the message of `send shutDown(7) to self`: the
// invoked behavioral feature types it and the arguments are its payload, a lone
// positional one also as `value`, which an accept binds its parameter to.
func (e *EvalContext) buildInvokedMessage(scope *symbols.Scope, invocation *ast.InvocationExpr, target string) (Message, error) {
	if invocation.Operand != nil {
		return Message{}, fmt.Errorf("send %s: a message is not sent through a receiver", ast.SimpleName(invocation.Type))
	}
	signalType, signal, err := e.messageType(scope, invocation.Type)
	if err != nil {
		return Message{}, err
	}
	return e.buildTypedMessage(scope, signalType, signal, target,
		messageArgs{typeRef: invocation.Type, args: e.operandsIn(invocation.Args, invocation.NamedArgs), invoked: true})
}

// buildConstructedMessage builds the message of `send new Telemetry(3) via
// antenna`: the constructed definition types it and the arguments bind its
// features, so an accept binds a Telemetry whose first feature is 3, never the 3.
// The occurrence is constructed at the send, so an argument no feature admits, or
// one beyond the features, is rejected there whether or not an accept consumes it.
func (e *EvalContext) buildConstructedMessage(scope *symbols.Scope, constructor *ast.ConstructorExpr, target string) (Message, error) {
	signal, err := e.constructedType(scope, constructor.Type, "send")
	if err != nil {
		return Message{}, err
	}
	if err := e.checkConstructorArity(signal, len(constructor.Args), "send "+signal.Name); err != nil {
		return Message{}, err
	}
	// A data value is no occurrence to construct: what is sent is the value, typed by the data type.
	args := e.operandsIn(constructor.Args, constructor.NamedArgs)
	if value, ok, err := e.constructedDataValue(signal, constructor, args, "send new "+signal.Name); ok || err != nil {
		return Message{SignalType: signal.Name, Signal: signal, Target: target, Payload: map[string]Value{}, Value: &value}, err
	}
	msg, inst, err := e.constructObject(func() (Message, error) {
		return e.buildTypedMessage(scope, signal.Name, signal, target,
			messageArgs{typeRef: constructor.Type, args: args})
	}, "send new "+signal.Name, true)
	if err != nil {
		return Message{}, err
	}
	msg.Value = &Value{Kind: ValInstance, Instance: inst.ID}
	return msg, nil
}

// evalConstructor evaluates `new T(…)` as a value: the object of T whose
// constructible features the arguments bind, read as what it denotes.
func (e *EvalContext) evalConstructor(x lowered) (Value, error) {
	constructor, args := x.constructor(), x.operands()
	typ, err := e.constructedType(e.scope, constructor.Type, "")
	if err != nil {
		return Value{}, err
	}
	what := "new " + typ.Name
	if err := e.checkConstructorArity(typ, len(args.positional), what); err != nil {
		return Value{}, err
	}
	if value, ok, err := e.constructedDataValue(typ, constructor, args, what); ok || err != nil {
		return value, err
	}
	// The object a usage's or feature's whole value constructs starts once that holds it.
	held := e.ctx.heldConstruction != nil && e.ctx.heldConstruction.expr == constructor
	_, inst, err := e.constructObject(func() (Message, error) {
		return e.buildTypedMessage(e.scope, typ.Name, typ, "",
			messageArgs{typeRef: constructor.Type, args: args, written: what})
	}, what, !held)
	if err != nil {
		return Value{}, err
	}
	if held {
		e.ctx.heldConstruction.object = inst
	}
	e.ctx.noteConstructed(inst)
	return e.ctx.objectValue(inst)
}

// constructedDataValue evaluates `new T(v)` of a data type T whose argument binds `self`:
// a data value is its own self (Base.kerml `DataValue::self`), so what is constructed is v,
// which must be a T. Not ok for a constructor binding no `self`.
func (e *EvalContext) constructedDataValue(typ *symbols.Symbol, constructor *ast.ConstructorExpr, args operands, what string) (Value, bool, error) {
	sem := e.ctx.model.semantics
	if sem == nil || !sem.IsDataType(typ) {
		return Value{}, false, nil
	}
	var self *lower.ExprEntry
	slots := sem.ConstructibleFeatures(typ)
	for i, arg := range args.positional {
		if i < len(slots) && sem.IsSelf(slots[i]) {
			self = arg
		}
	}
	for j, arg := range args.named {
		if feature, ok := e.ctx.resolveConstructorLabel(e.scope, constructor.Type, args.label(j)); ok && sem.IsSelf(feature) {
			if self != nil {
				return Value{}, false, fmt.Errorf("%s: self is bound twice", what)
			}
			self = arg
		}
	}
	if self == nil {
		return Value{}, false, nil
	}
	if args.count() != 1 {
		return Value{}, false, fmt.Errorf("%s: self is the whole value, bound together with a feature of it", what)
	}
	// A refused argument leaves nothing: the objects it made are rolled back.
	commit, rollback := e.ctx.beginJournal()
	value, err := e.selfValue(typ, self, what)
	if err != nil {
		rollback()
		return Value{}, false, err
	}
	commit()
	return value, true, nil
}

// selfValue evaluates the argument binding the `self` of a data type typ: one value
// (Base.kerml `self: Anything[1]`), a typ.
func (e *EvalContext) selfValue(typ *symbols.Symbol, self *lower.ExprEntry, what string) (Value, error) {
	value, err := e.evalExpr(lowered{entry: self})
	if err != nil {
		return Value{}, fmt.Errorf("eval argument self of %s: %w", what, err)
	}
	if msg := semantics.AssumedRange().HeldViolation(heldCountOf(&value)); msg != "" {
		return Value{}, fmt.Errorf("%s: self: %w: %s", what, ErrMultiplicityViolation, msg)
	}
	value = soleElement(value)
	conforms, refusal, err := e.ctx.valueConforms(e.scope, &value, typ, admitWritten)
	if err != nil {
		return Value{}, fmt.Errorf("%s: %w", what, err)
	}
	if !conforms {
		if refusal == "" {
			refusal = fmt.Sprintf("%s (%s) is not a %s", FormatValue(value), DescribeValue(value), SymbolText(typ))
		}
		return Value{}, fmt.Errorf("%s: self: %s", what, refusal)
	}
	return value, nil
}

// carriesSlot reports whether an object of typ holds the constructible feature slot
// in its shape; one it does not hold (`self`, `portionOfLife`) the runtime answers itself.
func (ctx *Context) carriesSlot(typ, slot *symbols.Symbol) bool {
	sem := ctx.model.semantics
	return slices.ContainsFunc(sem.ShapeFeatures(typ), func(f semantics.ShapeFeature) bool {
		return sem.ConstructibleFeatureFor(typ, f.Declared) == slot
	})
}

// errRuntimeAnswered refuses a constructor argument binding slot, a feature the object does not
// hold: an expression it evaluates, or one the run time answers (`self`). Named as written.
func errRuntimeAnswered(feature string, slot, typ *symbols.Symbol) error {
	if !semantics.IsShapeFeature(slot) {
		return fmt.Errorf("%s of %s is an expression the object evaluates; a constructor cannot bind a value to it", feature, typ.Name)
	}
	return fmt.Errorf("%s of %s is answered by the runtime itself; a constructor cannot bind it", feature, typ.Name)
}

// constructObject materializes the object `new T(…)` denotes (KerML §7.4.9): an occurrence
// whose life begins here and that performs T's behaviors. A construction that fails at any
// step — an argument, the materialization, a behavior's start — leaves nothing: the objects
// its arguments made, the values written and the messages sent along the way are rolled back.
// With start false the behaviors are left for the caller to start once the object is held.
func (e *EvalContext) constructObject(build func() (Message, error), what string, start bool) (Message, *Instance, error) {
	ctx := e.ctx
	commit, rollback := ctx.beginJournal()
	msg, err := build()
	if err != nil {
		rollback()
		return Message{}, nil, err
	}
	var value Value
	err = ctx.storedTogether(func() (err error) {
		value, err = ctx.materializeMessage(msg)
		return err
	})
	if err != nil {
		rollback()
		return Message{}, nil, fmt.Errorf("%s: %w", what, err)
	}
	inst := ctx.instances[value.Instance]
	if start {
		if err := ctx.startClassifierBehaviors(inst, len(ctx.created)); err != nil {
			rollback()
			return Message{}, nil, fmt.Errorf("%s: %w", what, err)
		}
	}
	commit()
	return msg, inst, nil
}

// checkConstructorArity rejects positional arguments beyond the constructed
// type's constructible features.
func (e *EvalContext) checkConstructorArity(typ *symbols.Symbol, positional int, what string) error {
	if e.ctx.model.semantics == nil {
		return nil
	}
	if n := len(e.ctx.model.semantics.ConstructibleFeatures(typ)); positional > n {
		return fmt.Errorf("%s: new %s takes %d argument(s), found %d", what, typ.Name, n, positional)
	}
	return nil
}

// constructedType resolves the type `new T(…)` instantiates: a definition, or a
// usage, which is a type too. A name that resolves to nothing or to no type is
// an error, reported under the statement (`send`) the constructor is written in.
func (e *EvalContext) constructedType(scope *symbols.Scope, typeRef *ast.QualifiedName, statement string) (*symbols.Symbol, error) {
	name := ast.QualifiedText(typeRef)
	prefix := "new"
	if statement != "" {
		prefix = statement + " new"
	}
	if name == "" {
		return nil, fmt.Errorf("%s: the constructor names no type", prefix)
	}
	if scope == nil || e.ctx == nil || e.ctx.model.resolver == nil {
		return nil, fmt.Errorf("%s %s: no scope resolves the type", prefix, name)
	}
	sym, ok := e.ctx.resolveQualified(scope, typeRef)
	if !ok || sym == nil {
		return nil, fmt.Errorf("%s %s: unresolved reference: %s", prefix, name, name)
	}
	switch sym.Decl.(type) {
	case *ast.Definition, *ast.Usage:
		return sym, nil
	}
	return nil, fmt.Errorf("%s %s: %s is a %s, not a type", prefix, name, name, sym.Kind)
}

// messageType names the type of an invoked message and resolves it to the
// definition it reaches, nil when it reaches none.
func (e *EvalContext) messageType(scope *symbols.Scope, typeRef *ast.QualifiedName) (string, *symbols.Symbol, error) {
	signalType := ast.SimpleName(typeRef)
	if signalType == "" {
		return "", nil, fmt.Errorf("send: the message names no signal")
	}
	signal, ok := e.definitionNamed(scope, typeRef)
	if !ok {
		return signalType, nil, nil
	}
	return signal.Name, signal, nil
}

// buildTypedMessage builds a message typed by signal, named typeRef, carrying each
// argument under the feature it binds: a positional one the feature at its position
// (`argN` where the type has none), a label the feature it names. Binding one feature
// twice, by position and label or by two labels, is an error rather than the last
// value. An invocation's arguments bind what the invoked type holds, an expression taking no
// position, and a lone positional one is also the message's Value.
// Errors name the construct as written, `send T` unless stated otherwise.
type messageArgs struct {
	typeRef *ast.QualifiedName
	args    operands
	invoked bool
	written string
}

func (e *EvalContext) buildTypedMessage(scope *symbols.Scope, signalType string, signal *symbols.Symbol, target string, in messageArgs) (Message, error) {
	typeRef, args, named, invoked := in.typeRef, in.args.positional, in.args.named, in.invoked
	written := in.written
	if written == "" {
		written = "send " + signalType
	}
	msg := Message{SignalType: signalType, Signal: signal, Target: target,
		Payload: make(map[string]Value, len(args)+len(named))}
	var slots []*symbols.Symbol
	if signal != nil && e.ctx != nil && e.ctx.model.semantics != nil {
		slots = e.ctx.model.semantics.ConstructibleFeatures(signal)
		if invoked {
			slots = slices.DeleteFunc(slices.Clone(slots), func(slot *symbols.Symbol) bool { return !semantics.IsShapeFeature(slot) })
		}
	}
	bound := make(map[*symbols.Symbol]string, len(args)+len(named))
	for i, arg := range args {
		value, err := e.evalExpr(lowered{entry: arg})
		if err != nil {
			return Message{}, fmt.Errorf("eval argument %d of %s: %w", i+1, written, err)
		}
		name := fmt.Sprintf("arg%d", i+1)
		if i < len(slots) {
			if !e.ctx.carriesSlot(signal, slots[i]) {
				return Message{}, fmt.Errorf("%s: %w", written, errRuntimeAnswered(slots[i].Name, slots[i], signal))
			}
			name = slots[i].Name
			bound[slots[i]] = name
		}
		msg.Payload[name] = value
		if invoked && len(args) == 1 && len(named) == 0 {
			msg.Value = &value
		}
	}
	for j, arg := range named {
		labeled := in.args.label(j)
		label := ast.QualifiedText(labeled)
		if label == "" {
			return Message{}, fmt.Errorf("%s: an argument is named by nothing", written)
		}
		name, err := e.constructorLabel(scope, signal, typeRef, labeled, bound)
		if err != nil {
			return Message{}, fmt.Errorf("%s: %w", written, err)
		}
		if _, twice := msg.Payload[name]; twice {
			return Message{}, fmt.Errorf("%s: %s is bound twice", written, label)
		}
		value, err := e.evalExpr(lowered{entry: arg})
		if err != nil {
			return Message{}, fmt.Errorf("eval argument %s of %s: %w", label, written, err)
		}
		msg.Payload[name] = value
	}
	return msg, nil
}

// constructorLabel returns the shape name of the member of signal a constructor
// label names (resolved as the checker does); a foreign, masked or rebound feature is an error.
func (e *EvalContext) constructorLabel(scope *symbols.Scope, signal *symbols.Symbol, typeRef, qn *ast.QualifiedName, bound map[*symbols.Symbol]string) (string, error) {
	label := ast.QualifiedText(qn)
	if signal == nil || e.ctx == nil || e.ctx.model.resolver == nil || e.ctx.model.semantics == nil {
		if len(qn.Parts) != 1 {
			return "", fmt.Errorf("%s is not a feature of %s", label, ast.SimpleName(typeRef))
		}
		return qn.Parts[0].Text, nil
	}
	feature, ok := e.ctx.resolveConstructorLabel(scope, typeRef, qn)
	if !ok || feature == nil || !slices.Contains(e.ctx.model.semantics.MembersOf(signal), feature) {
		return "", fmt.Errorf("%s is not a feature of %s", label, signal.Name)
	}
	shape := e.ctx.model.semantics.ShapeFeatures(signal)
	i := slices.IndexFunc(shape, func(f semantics.ShapeFeature) bool {
		return f.Declared == feature || f.Symbol == feature
	})
	if i < 0 {
		if slot := e.ctx.model.semantics.ConstructibleFeatureFor(signal, feature); slot != nil {
			return "", errRuntimeAnswered(label, slot, signal)
		}
		return "", fmt.Errorf("%s is not a feature of %s", label, signal.Name)
	}
	slot := e.ctx.model.semantics.ConstructibleFeatureFor(signal, shape[i].Declared)
	if slot == nil {
		return "", fmt.Errorf("%s is not a feature a constructor of %s binds", label, signal.Name)
	}
	name := shape[i].Name
	if earlier, twice := bound[slot]; twice {
		if earlier == name {
			return "", fmt.Errorf("%s is bound twice", name)
		}
		return "", fmt.Errorf("%s and %s are one feature, bound twice", earlier, name)
	}
	bound[slot] = name
	return name, nil
}

// eventName names a dispatched occurrence as lower.TriggerName names the triggers it
// matches, from the occurrence itself so the name is the same whichever took it.
// A message sent from an event feature is that feature's occurrence, named as
// the accept subsetting it is written, so same-typed events stay apart.
func eventName(event *Event) string {
	switch payload := event.Payload.(type) {
	case Message:
		if payload.EventName != "" {
			return "accept :> " + payload.EventName
		}
		return "accept " + orAny(payload.SignalType)
	case Call:
		return "call " + orAny(payload.Operation)
	}
	switch event.Type {
	case eventTime:
		return "time"
	case eventChange:
		return "change"
	default:
		return event.Type.String()
	}
}

// viaSuffix describes the port an accept waits on, for an error message, or
// nothing when it waits on none.
func viaSuffix(port string) string {
	if port == "" {
		return ""
	}
	return " via " + port
}

// orAny names a type or operation, or reports that any is accepted when the
// model named none.
func orAny(name string) string {
	if name == "" {
		return "any"
	}
	return name
}

// namedType reports the definition expr names when it names a type definition
// rather than denoting a value.
func (e *EvalContext) namedType(scope *symbols.Scope, expr ast.Node) (*symbols.Symbol, bool) {
	return e.definitionNamed(scope, ast.AsQualifiedName(expr))
}

// definitionNamed resolves a name to the definition it reaches (resolution
// already follows an alias to its element) or reports that it names none.
func (e *EvalContext) definitionNamed(scope *symbols.Scope, qname *ast.QualifiedName) (*symbols.Symbol, bool) {
	if qname == nil || scope == nil || e.ctx == nil || e.ctx.model.resolver == nil {
		return nil, false
	}
	sym, ok := e.ctx.resolveQualified(scope, qname)
	if !ok || sym == nil {
		return nil, false
	}
	if !isDefinitionSymbol(sym) {
		return nil, false
	}
	return sym, true
}

// objectSignalSymbol is the definition an object sent as a message
// materializes, which is the type an accept of it matches by conformance.
func (ctx *Context) objectSignalSymbol(id int64) *symbols.Symbol {
	inst, ok := ctx.instances[id]
	if !ok || inst == nil || ctx.model.semantics == nil {
		return nil
	}
	if isDefinitionSymbol(inst.Type) {
		return inst.Type
	}
	for _, sup := range ctx.model.semantics.AllSupertypes(inst.Type) {
		if isDefinitionSymbol(sup) {
			return sup
		}
	}
	return nil
}

// isDefinitionSymbol reports whether a symbol declares a definition, not a usage.
func isDefinitionSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	_, isDef := sym.Decl.(*ast.Definition)
	return isDef
}

// valueTypeName names the type of a value, as a send statement's signal type.
func valueTypeName(v Value) string {
	switch v.Kind {
	case ValString:
		return semantics.StringTypeName
	case ValConst:
		return semantics.ScalarTypeName(v.Const.Kind)
	}
	return ""
}
