package lower

import (
	"go/token"
	"reflect"
	"strings"
	"testing"
)

// fieldDisposition says what the closed form does with one field of a lowered record.
type fieldDisposition int

const (
	// fieldClosed is written to the form, a symbol, scope or graph as an index.
	fieldClosed fieldDisposition = iota + 1
	// fieldTree is a syntax handle: the form writes what it names through the record's other fields.
	fieldTree
	// fieldOrigin is a span or a document name, which the form leaves to the trace map.
	fieldOrigin
	// fieldDerived is computed from what the form carries.
	fieldDerived
	// fieldWorking is lowering's own state, which nothing reads once the graph is sealed.
	fieldWorking
)

// closedFields classifies every field of every record the closed form is written
// from; a field added to one of them fails the test below until it is classified.
var closedFields = map[string]fieldDisposition{
	"ActionGraph.Scope":                 fieldClosed,
	"ActionGraph.Attributes":            fieldClosed,
	"ActionGraph.Parameters":            fieldClosed,
	"ActionGraph.nodes":                 fieldClosed,
	"ActionGraph.draft":                 fieldWorking,
	"ActionGraph.ids":                   fieldWorking,
	"ActionGraph.Origins":               fieldClosed,
	"ActionGraph.Kinds":                 fieldClosed,
	"ActionGraph.Provenance":            fieldWorking,
	"ActionGraph.footprints":            fieldDerived,
	"ActionGraph.footprintsOnce":        fieldDerived,
	"ActionGraph.bindingFootprints":     fieldDerived,
	"ActionGraph.bindingFootprintsOnce": fieldDerived,
	"ActionGraph.incoming":              fieldDerived,
	"ActionGraph.incomingOnce":          fieldDerived,
	"ActionGraph.hosts":                 fieldDerived,
	"ActionGraph.inPlace":               fieldDerived,
	"ActionGraph.Bindings":              fieldClosed,
	"ActionGraph.OwnBindings":           fieldClosed,
	"ActionGraph.ValueBindings":         fieldClosed,
	"ActionGraph.Enclosing":             fieldClosed,
	"ActionGraph.enclosingNode":         fieldClosed,
	"ActionGraph.initial":               fieldClosed,
	"ActionGraph.concurrent":            fieldClosed,
	"ActionGraph.Invalid":               fieldClosed,
	"ActionGraph.finals":                fieldClosed,
	"ActionGraph.flowSources":           fieldDerived,
	"ActionGraph.Connections":           fieldClosed,
	"ActionGraph.UnstatedCaseFlow":      fieldClosed,
	"ActionGraph.resolver":              fieldWorking,
	"ActionGraph.sem":                   fieldWorking,
	"ActionGraph.isolated":              fieldDerived,
	"ActionGraph.isolatedOf":            fieldDerived,
	"ActionGraph.Exprs":                 fieldClosed,
	"ActionGraph.Ends":                  fieldClosed,
	"ActionGraph.lowering":              fieldWorking,
	"ActionGraph.unfolded":              fieldWorking,
	"ActionGraph.unfoldMu":              fieldWorking,
	"ActionGraph.inherited":             fieldClosed,
	"ActionGraph.generals":              fieldClosed,
	"ActionGraph.declaredIn":            fieldClosed,
	"Attribute.Name":                    fieldClosed,
	"Attribute.Direction":               fieldClosed,
	"Attribute.IsResult":                fieldClosed,
	"Attribute.Type":                    fieldClosed,
	"Attribute.value":                   fieldTree,
	"Attribute.ValueID":                 fieldClosed,
	"Attribute.Binding":                 fieldClosed,
	"Attribute.Node":                    fieldTree,
	"Attribute.Scope":                   fieldClosed,
	"Attribute.Optional":                fieldClosed,
	"Attribute.Symbol":                  fieldClosed,
	"Attribute.Shadowed":                fieldClosed,
	"Feature.Name":                      fieldClosed,
	"Feature.Direction":                 fieldClosed,
	"Feature.IsResult":                  fieldClosed,
	"Feature.ValueID":                   fieldClosed,
	"Feature.value":                     fieldTree,
	"Feature.Binding":                   fieldClosed,
	"Feature.Node":                      fieldTree,
	"Feature.Scope":                     fieldClosed,
	"Feature.Symbol":                    fieldClosed,
	"Feature.Shadowed":                  fieldClosed,
	"flowNode.edges":                    fieldClosed,
	"flowNode.multiplicity":             fieldTree,
	"flowNode.flows":                    fieldClosed,
	"flowNode.body":                     fieldClosed,
	"flowNode.features":                 fieldClosed,
	"flowNode.scope":                    fieldClosed,
	"flowNode.accept":                   fieldClosed,
	"flowNode.subflow":                  fieldClosed,
	"flowNode.statementRun":             fieldClosed,
	"flowNode.order":                    fieldClosed,
	"flowNode.blockNodes":               fieldTree,
	"flowNode.performs":                 fieldClosed,
	"flowNode.mergedType":               fieldClosed,
	"ActionEdge.source":                 fieldTree,
	"ActionEdge.target":                 fieldTree,
	"ActionEdge.SourceID":               fieldClosed,
	"ActionEdge.TargetID":               fieldClosed,
	"ActionEdge.guard":                  fieldTree,
	"ActionEdge.GuardID":                fieldClosed,
	"ActionEdge.decl":                   fieldTree,
	"ActionEdge.Probability":            fieldClosed,
	"ActionEdge.Name":                   fieldClosed,
	"ActionEdge.sourceMultiplicity":     fieldTree,
	"ActionEdge.targetMultiplicity":     fieldTree,
	"ActionEdge.DeclaredOrder":          fieldClosed,
	"ActionEdge.Carries":                fieldClosed,
	"ActionEdge.Flow":                   fieldClosed,
	"ActionEdge.gate":                   fieldTree,
	"ActionEdge.Else":                   fieldClosed,
	"Probability.expr":                  fieldTree,
	"Probability.ExprID":                fieldClosed,
	"Probability.node":                  fieldTree,
	"ObjectFlow.Name":                   fieldClosed,
	"ObjectFlow.SourcePin":              fieldClosed,
	"ObjectFlow.TargetPin":              fieldClosed,
	"ObjectFlow.target":                 fieldTree,
	"ObjectFlow.SourceID":               fieldClosed,
	"ObjectFlow.TargetID":               fieldClosed,
	"ObjectFlow.Kind":                   fieldClosed,
	"ObjectFlow.decl":                   fieldTree,
	"ObjectFlow.gate":                   fieldTree,
	"ObjectFlow.Index":                  fieldDerived,
	"Assert.Node":                       fieldTree,
	"Assert.Sym":                        fieldClosed,
	"Assert.Scope":                      fieldClosed,
	"Assign.Target":                     fieldClosed,
	"Assign.Qualified":                  fieldClosed,
	"Assign.Owner":                      fieldClosed,
	"Assign.Feature":                    fieldClosed,
	"Assign.Chain":                      fieldClosed,
	"Assign.value":                      fieldTree,
	"Assign.ValueID":                    fieldClosed,
	"Assign.Node":                       fieldTree,
	"Assign.Scope":                      fieldClosed,
	"AssignTarget.base":                 fieldTree,
	"AssignTarget.BaseID":               fieldClosed,
	"AssignTarget.Steps":                fieldClosed,
	"AssignTarget.Text":                 fieldClosed,
	"Block.Statements":                  fieldClosed,
	"Block.Node":                        fieldTree,
	"Block.Order":                       fieldClosed,
	"Block.Scope":                       fieldClosed,
	"Block.Graph":                       fieldClosed,
	"Block.Own":                         fieldClosed,
	"Block.Stated":                      fieldClosed,
	"StatementOrder.fixed":              fieldClosed,
	"StatementOrder.footprints":         fieldDerived,
	"StatementOrder.dependent":          fieldClosed,
	"StatementOrder.shared":             fieldClosed,
	"StatementOrder.before":             fieldClosed,
	"StatementOrder.skipped":            fieldClosed,
	"StatementOrder.sequenced":          fieldClosed,
	"Declare.Name":                      fieldClosed,
	"Declare.value":                     fieldTree,
	"Declare.ValueID":                   fieldClosed,
	"Declare.Binding":                   fieldClosed,
	"Declare.BodyData":                  fieldClosed,
	"Declare.node":                      fieldTree,
	"Declare.Scope":                     fieldClosed,
	"Declare.Symbol":                    fieldClosed,
	"Declare.Restated":                  fieldClosed,
	"DeclareUsage.Name":                 fieldClosed,
	"DeclareUsage.node":                 fieldTree,
	"DeclareUsage.Scope":                fieldClosed,
	"Effect.Kind":                       fieldClosed,
	"Effect.Node":                       fieldTree,
	"Effect.Scope":                      fieldClosed,
	"Effect.Terminates":                 fieldClosed,
	"Effect.target":                     fieldTree,
	"Effect.Terminated":                 fieldDerived,
	"Effect.targetExpr":                 fieldTree,
	"Effect.TargetExprID":               fieldClosed,
	"Effect.Started":                    fieldClosed,
	"StartedBehavior.Text":              fieldDerived, // the closed started expression as written
	"StartedBehavior.Chained":           fieldDerived, // whether the started expression is a chain
	"StartedBehavior.Performer":         fieldDerived, // the operand of the closed started expression
	"StartedBehavior.Member":            fieldDerived, // what the started expression denotes in the effect's scope
	"If.condition":                      fieldTree,
	"If.ConditionID":                    fieldClosed,
	"If.Then":                           fieldClosed,
	"If.Else":                           fieldClosed,
	"If.node":                           fieldTree,
	"If.Scope":                          fieldClosed,
	"Loop.Kind":                         fieldClosed,
	"Loop.condition":                    fieldTree,
	"Loop.ConditionID":                  fieldClosed,
	"Loop.until":                        fieldTree,
	"Loop.UntilID":                      fieldClosed,
	"Loop.Variable":                     fieldClosed,
	"Loop.VariableSymbol":               fieldClosed,
	"Loop.Bound":                        fieldClosed,
	"Loop.collection":                   fieldTree,
	"Loop.CollectionID":                 fieldClosed,
	"Loop.Body":                         fieldClosed,
	"Loop.BodyAction":                   fieldClosed,
	"Loop.Node":                         fieldTree,
	"Loop.Scope":                        fieldClosed,
	"Return.value":                      fieldTree,
	"Return.ValueID":                    fieldClosed,
	"Return.node":                       fieldTree,
	"Return.Scope":                      fieldClosed,
	"Send.message":                      fieldTree,
	"Send.MessageID":                    fieldClosed,
	"Send.Target":                       fieldClosed,
	"Send.TargetSym":                    fieldClosed,
	"Send.node":                         fieldTree,
	"Send.TargetPath":                   fieldClosed,
	"Send.targetExpr":                   fieldTree,
	"Send.TargetExprID":                 fieldClosed,
	"Send.IsVia":                        fieldClosed,
	"Send.ViaSelf":                      fieldClosed,
	"Send.Receiver":                     fieldClosed,
	"Send.ReceiverPath":                 fieldClosed,
	"Send.receiverExpr":                 fieldTree,
	"Send.ReceiverExprID":               fieldClosed,
	"Send.Scope":                        fieldClosed,
	"Unsupported.Description":           fieldClosed,
	"Unsupported.node":                  fieldTree,
	"Unsupported.Scope":                 fieldClosed,
	"TypeName.Parts":                    fieldClosed,
	"TypeName.Global":                   fieldClosed,
	"NamePart.Text":                     fieldClosed,
	"NamePart.Chained":                  fieldClosed,
	"Accept.ParamName":                  fieldClosed,
	"Accept.SignalType":                 fieldClosed,
	"Accept.ViaPort":                    fieldClosed,
	"Accept.ViaSelf":                    fieldClosed,
	"Accept.subsets":                    fieldTree,
	"Accept.SubsetsID":                  fieldClosed,
	"Accept.SubsetsHolderID":            fieldDerived, // the operand of the closed subsets chain
	"Accept.trigger":                    fieldTree,
	"Accept.Awaits":                     fieldDerived,
	"Accept.TriggerExprID":              fieldClosed,
	"Accept.Scope":                      fieldClosed,
	"Accept.Keeper":                     fieldClosed,
	"Accept.Payload":                    fieldClosed,
	"Subflow.Graph":                     fieldClosed,
	"Subflow.Err":                       fieldClosed,
	"Subflow.Deferred":                  fieldClosed,
	"PerformedType.Target":              fieldClosed,
	"PerformedType.Referrer":            fieldClosed,
	"PerformedType.Name":                fieldDerived, // the last segment of target or of referrer's reference
	"PerformedType.Path":                fieldDerived, // the chain of referrer as written
	"PerformedType.Segments":            fieldDerived, // the segments of target
	"PerformedType.Global":              fieldDerived, // the leading `::` of target
	"PerformedType.Callee":              fieldDerived, // what the name denotes in Scope
	"PerformedType.Referenced":          fieldDerived, // whether referrer names the action
	"PerformedType.Named":               fieldDerived, // whether a name was written
	"PerformedType.Simple":              fieldDerived, // whether the name is one segment
	"PerformedType.Chained":             fieldDerived, // whether referrer names a chain
	"PerformedType.Self":                fieldDerived, // whether Callee is referrer
	"PerformedType.Performer":           fieldDerived, // the operand of referrer's chain
	"PerformedType.Scope":               fieldClosed,
	"Origin.Doc":                        fieldOrigin,
	"Origin.Span":                       fieldOrigin,
	"Origin.Path":                       fieldClosed,
	"Origin.Element":                    fieldClosed,
	"Origin.Kind":                       fieldClosed,
	"Origin.Name":                       fieldClosed,
	"Origin.Docs":                       fieldOrigin,
	"Transition.Name":                   fieldClosed,
	"Transition.decl":                   fieldTree,
	"Transition.Origin":                 fieldClosed,
	"Transition.source":                 fieldTree,
	"Transition.target":                 fieldTree,
	"Transition.SourceRef":              fieldClosed,
	"Transition.TargetRef":              fieldClosed,
	"Transition.owner":                  fieldTree,
	"Transition.OwnerID":                fieldClosed,
	"Transition.trigger":                fieldTree,
	"Transition.SignalType":             fieldClosed,
	"Transition.subsets":                fieldTree,
	"Transition.SubsetsID":              fieldClosed,
	"Transition.SubsetsHolderID":        fieldDerived, // the operand of the closed subsets chain
	"Transition.Operation":              fieldClosed,
	"Transition.Parameters":             fieldClosed,
	"Transition.Awaits":                 fieldDerived,
	"Transition.TriggerExprID":          fieldClosed,
	"Transition.Accepted":               fieldClosed,
	"Transition.guard":                  fieldTree,
	"Transition.GuardID":                fieldClosed,
	"Transition.Effect":                 fieldClosed,
	"Transition.Via":                    fieldClosed,
	"Transition.ViaSelf":                fieldClosed,
	"Transition.Scope":                  fieldClosed,
	"Transition.BodyScope":              fieldClosed,
	"Transition.Probability":            fieldClosed,
	"Transition.GroupKey":               fieldClosed,
	"VertexRef.Kind":                    fieldClosed,
	"VertexRef.Index":                   fieldClosed,
	"StateBehavior.node":                fieldTree,
	"StateBehavior.ID":                  fieldDerived,
	"StateBehavior.Name":                fieldClosed,
	"StateBehavior.Written":             fieldDerived,
	"StateBehavior.Body":                fieldClosed,
	"StateBehavior.nodes":               fieldTree,
	"StateBehavior.multiplicities":      fieldTree,
	"StateBehavior.multiplicity":        fieldTree,
	"StateBehavior.Scope":               fieldClosed,
	"StateBehavior.owner":               fieldTree,
	"StateBehavior.OwnerID":             fieldClosed,
	"StateBehavior.block":               fieldTree,
	"StateBehavior.StepOf":              fieldDerived,
	"StateBehavior.Ordered":             fieldClosed,
	"PinBinding.node":                   fieldTree,
	"PinBinding.path":                   fieldTree,
	"PinBinding.Pin":                    fieldClosed,
	"PinBinding.other":                  fieldTree,
	"PinBinding.OtherID":                fieldClosed,
	"PinBinding.OtherEndID":             fieldClosed,
	"PinBinding.otherNode":              fieldTree,
	"PinBinding.otherPath":              fieldTree,
	"PinBinding.NodeID":                 fieldClosed,
	"PinBinding.OtherNodeID":            fieldClosed,
	"PinBinding.PathNodes":              fieldDerived,
	"PinBinding.OtherPathNodes":         fieldDerived,
	"PinBinding.OtherPin":               fieldClosed,
	"PinBinding.OtherChain":             fieldClosed,
	"PinBinding.OtherFeature":           fieldClosed,
	"PinBinding.OtherOwner":             fieldClosed,
	"PinBinding.OtherOwnerConstraints":  fieldClosed,
	"PinBinding.OtherFeatureSym":        fieldClosed,
	"PinBinding.OtherParameter":         fieldClosed,
	"PinBinding.Scope":                  fieldClosed,
	"PinBinding.Origin":                 fieldOrigin,
	"PinBinding.Sym":                    fieldDerived, // PinSym for a value, the Sym of the binding it was read from otherwise
	"PinBinding.Name":                   fieldDerived, // the form's name of a `bind`
	"PinBinding.DeclaredName":           fieldClosed,
	"PinBinding.PinSym":                 fieldClosed,
	"PinBinding.FromValue":              fieldClosed,
	"PinBinding.InitializerOnly":        fieldDerived, // false for every binding the form carries
	"OwnBinding.Ends":                   fieldClosed,
	"OwnBinding.In":                     fieldClosed,
	"OwnBinding.Binding":                fieldClosed,
	"Binding.Ends":                      fieldClosed,
	"Binding.Scope":                     fieldClosed,
	"Binding.Sym":                       fieldClosed,
	"Binding.decl":                      fieldTree,
	"Binding.Origin":                    fieldClosed,
	"Binding.Name":                      fieldDerived, // the name of Sym where the connector is a `bind`
	"Binding.multiplicity":              fieldTree,
	"Binding.Links":                     fieldDerived, // the bounds of Multiplicity, read in Scope
	"BindingEnd.Path":                   fieldClosed,
	"BindingEnd.expr":                   fieldTree,
	"BindingEnd.ExprID":                 fieldClosed,
	"BindingEnd.index":                  fieldTree,
	"BindingEnd.IndexID":                fieldClosed,
	"BindingEnd.multiplicity":           fieldTree,
	"BindingEnd.Links":                  fieldDerived, // the bounds of Multiplicity, read in the binding's scope
	"BindingEnd.Via":                    fieldClosed,
	"BindingEnd.Default":                fieldClosed,
	"Hop.Feature":                       fieldClosed,
	"Hop.Anonymous":                     fieldTree,
	"Connection.Ends":                   fieldClosed,
	"Connection.Name":                   fieldClosed,
	"Connection.Variation":              fieldClosed,
	"Connection.Variant":                fieldClosed,
	"Connection.VariationDecl":          fieldClosed,
	"Connection.Owner":                  fieldClosed,
	"Connection.Scope":                  fieldClosed,
	"ConnectionEnd.Path":                fieldClosed,
	"ConnectionEnd.target":              fieldTree,
	"ConnectionEnd.index":               fieldTree,
	"ExprTable.entries":                 fieldClosed,
	"ExprTable.resolver":                fieldWorking,
	"ExprTable.interned":                fieldWorking,
	"ExprTable.mu":                      fieldWorking,
	"ExprEntry.Expr":                    fieldClosed,
	"ExprEntry.Tree":                    fieldTree,
	"ExprEntry.Scope":                   fieldClosed,
	"ExprEntry.Operands":                fieldDerived,
	"ExprEntry.Answer":                  fieldDerived,
	"ExprEntry.Within":                  fieldDerived, // the body scope of Scope and Expr
	"Expr.Kind":                         fieldClosed,
	"Expr.Op":                           fieldClosed,
	"Expr.Bracket":                      fieldClosed,
	"Expr.Global":                       fieldClosed,
	"Expr.Receiver":                     fieldClosed,
	"Expr.Applied":                      fieldClosed,
	"Expr.Origin":                       fieldOrigin,
	"Expr.Args":                         fieldClosed,
	"Expr.Named":                        fieldClosed,
	"Expr.Ref":                          fieldClosed,
	"Expr.Path":                         fieldClosed,
	"Expr.Chain":                        fieldClosed,
	"Expr.Params":                       fieldClosed,
	"Expr.Result":                       fieldClosed,
	"Expr.Locals":                       fieldClosed,
	"Expr.Const":                        fieldDerived,
	"Expr.Text":                         fieldClosed,
	"SymbolRef.Sym":                     fieldClosed,
	"SymbolRef.Name":                    fieldClosed,
	"SymbolRef.Span":                    fieldOrigin,
	"Inherited.decl":                    fieldTree,
	"Inherited.Body":                    fieldClosed,
	"StateGraph.Scope":                  fieldClosed,
	"StateGraph.Attributes":             fieldClosed,
	"StateGraph.MachineParallel":        fieldClosed,
	"StateGraph.machineID":              fieldClosed,
	"StateGraph.endpoints":              fieldWorking,
	"StateGraph.machineDecl":            fieldTree,
	"StateGraph.resolver":               fieldWorking,
	"StateGraph.sem":                    fieldWorking,
	"StateGraph.isolated":               fieldDerived,
	"StateGraph.Exprs":                  fieldClosed,
	"StateGraph.draft":                  fieldWorking,
	"StateGraph.machine":                fieldTree,
	"StateGraph.states":                 fieldClosed,
	"StateGraph.regions":                fieldClosed,
	"StateGraph.pseudos":                fieldClosed,
	"StateGraph.terminates":             fieldClosed,
	"StateGraph.idOf":                   fieldWorking,
	"StateGraph.regionIDOf":             fieldWorking,
	"StateGraph.pseudoIDOf":             fieldWorking,
	"StateGraph.stateOrder":             fieldClosed,
	"StateGraph.pseudoOrder":            fieldClosed,
	"StateGraph.compositeOrder":         fieldClosed,
	"StateGraph.topRegions":             fieldClosed,
	"StateGraph.initial":                fieldClosed,
	"StateGraph.bodyEntries":            fieldClosed,
	"StateGraph.machineRTC":             fieldClosed,
	"StateGraph.vertexRefs":             fieldWorking,
	"StateGraph.features":               fieldClosed,
	"StateGraph.Origins":                fieldClosed,
	"StateGraph.RegionOrigins":          fieldClosed,
	"StateGraph.PseudoOrigins":          fieldClosed,
	"StateGraph.TransID":                fieldClosed,
	"StateGraph.TransOrigins":           fieldClosed,
	"StateGraph.Provenance":             fieldWorking,
	"StateGraph.transitionFootprints":   fieldDerived,
	"StateGraph.branchFootprints":       fieldDerived,
	"StateGraph.behaviorFootprints":     fieldDerived,
	"StateGraph.footprintsOnce":         fieldDerived,
	"StateGraph.behaviorCount":          fieldDerived,
	"StateGraph.behaviorOrders":         fieldDerived,
	"StateGraph.branchFromMu":           fieldDerived,
	"StateGraph.branchFrom":             fieldDerived,
	"StateGraph.transitionSteps":        fieldDerived,
	"StateGraph.stepsOnce":              fieldDerived,
	"StateGraph.Connections":            fieldClosed,
	"StateGraph.inherited":              fieldClosed,
	"StateGraph.declaredIn":             fieldClosed,
	"StateGraph.attributeScope":         fieldClosed,
	"RunToCompletion.value":             fieldTree,
	"RunToCompletion.ValueID":           fieldClosed,
	"RunToCompletion.ValueScope":        fieldClosed,
	"RunToCompletion.valueOwner":        fieldTree,
	"RunToCompletion.scope":             fieldTree,
	"StateBehaviors.Entry":              fieldClosed,
	"StateBehaviors.Do":                 fieldClosed,
	"StateBehaviors.Exit":               fieldClosed,
	"EntryTransition.decl":              fieldTree,
	"EntryTransition.guard":             fieldTree,
	"EntryTransition.GuardID":           fieldClosed,
	"EntryTransition.target":            fieldTree,
	"EntryTransition.via":               fieldTree,
	"EntryTransition.TargetID":          fieldClosed,
	"EntryTransition.ViaID":             fieldClosed,
	"EntryTransition.Effect":            fieldClosed,
	"EntryTransition.Scope":             fieldClosed,
	"EntryTransition.Origin":            fieldClosed,
	"EntryTransition.SourceText":        fieldClosed,
	"ForkPlan.owner":                    fieldTree,
	"ForkPlan.branches":                 fieldTree,
	"JoinPlan.owner":                    fieldTree,
	"JoinPlan.Regions":                  fieldClosed,
	"machineState.parent":               fieldClosed,
	"machineState.region":               fieldClosed,
	"machineState.hiddenRegion":         fieldClosed,
	"machineState.regions":              fieldClosed,
	"machineState.hidden":               fieldClosed,
	"machineState.parallel":             fieldClosed,
	"machineState.completing":           fieldClosed,
	"machineState.initial":              fieldClosed,
	"machineState.scope":                fieldClosed,
	"machineState.behaviors":            fieldClosed,
	"machineState.attributes":           fieldClosed,
	"machineState.rtc":                  fieldClosed,
	"machineState.transitions":          fieldClosed,
	"machineState.entries":              fieldClosed,
	"machineState.decl":                 fieldTree,
	"machineState.inherited":            fieldWorking,
	"machineRegion.owner":               fieldClosed,
	"machineRegion.initial":             fieldClosed,
	"machineRegion.state":               fieldClosed,
	"machineRegion.forks":               fieldClosed,
	"machineRegion.entries":             fieldClosed,
	"machineRegion.decl":                fieldTree,
	"machinePseudo.owner":               fieldClosed,
	"machinePseudo.region":              fieldClosed,
	"machinePseudo.fork":                fieldClosed,
	"machinePseudo.join":                fieldClosed,
	"machinePseudo.transitions":         fieldClosed,
	"machineTerminate.usage":            fieldTree,
	"machineTerminate.owner":            fieldClosed,
	"machineTerminate.behavior":         fieldClosed,
	"machineTerminate.completion":       fieldClosed,
	"machineTerminate.transitions":      fieldClosed,
	"DeferredSubflow.owner":             fieldWorking,
	"DeferredSubflow.node":              fieldWorking,
	"DeferredSubflow.scope":             fieldWorking,
	"DeferredSubflow.target":            fieldWorking,
	"DeferredSubflow.graph":             fieldClosed,
	"DeferredSubflow.err":               fieldClosed,
	"DeferredSubflow.done":              fieldWorking,
	"DeferredSubflow.mu":                fieldWorking,
}

// closedStatements are the statement kinds a body holds, which the form's statement switch covers.
var closedStatements = []reflect.Type{
	reflect.TypeFor[Assert](), reflect.TypeFor[Assign](), reflect.TypeFor[Block](), reflect.TypeFor[Declare](),
	reflect.TypeFor[DeclareUsage](), reflect.TypeFor[Effect](), reflect.TypeFor[If](), reflect.TypeFor[Loop](),
	reflect.TypeFor[Return](), reflect.TypeFor[Send](), reflect.TypeFor[Unsupported](),
}

// treeHandlesRead are the syntax handles code outside lowering still reads; a handle
// leaves the list, which only shrinks, when its last reader asks the closed fields.
var treeHandlesRead = map[string]bool{
	"Attribute.Node": true,
	"Feature.Node":   true,
	"Assert.Node":    true,
	"Assign.Node":    true,
	"Block.Node":     true,
	"Effect.Node":    true,
	"Loop.Node":      true,
	"Hop.Anonymous":  true,
	"ExprEntry.Tree": true,
}

// A syntax handle is lowering's own: nothing outside the package may read one that
// is not listed, and a listed one that is gone or already unexported is stale.
func TestTreeHandlesAreUnexportedUnlessListed(t *testing.T) {
	t.Parallel()
	for key, disposition := range closedFields {
		if disposition != fieldTree {
			continue
		}
		record, field, _ := strings.Cut(key, ".")
		exported := token.IsExported(record) && token.IsExported(field)
		if exported && !treeHandlesRead[key] {
			t.Errorf("%s is a syntax handle readable outside lowering: unexport it", key)
		}
		if !exported && treeHandlesRead[key] {
			t.Errorf("%s is listed as read outside lowering and is not exported: unlist it", key)
		}
	}
	for key := range treeHandlesRead {
		if closedFields[key] != fieldTree {
			t.Errorf("%s is listed and is not a syntax handle of a lowered record: unlist it", key)
		}
	}
}

// Every field of a record reachable from a lowered graph is classified, and no
// classification names a field that is gone.
func TestClosedFormClassifiesEveryField(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	visited := map[reflect.Type]bool{}
	var visit func(typ reflect.Type)
	visit = func(typ reflect.Type) {
		switch typ.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			visit(typ.Elem())
			return
		case reflect.Map:
			visit(typ.Key())
			visit(typ.Elem())
			return
		case reflect.Interface:
			if typ == reflect.TypeFor[Statement]() {
				for _, impl := range closedStatements {
					visit(impl)
				}
			}
			return
		case reflect.Struct:
		default:
			return
		}
		pkg := typ.PkgPath()
		if visited[typ] || !(strings.HasSuffix(pkg, "/internal/ir/lower") || strings.HasSuffix(pkg, "/internal/ir/program")) {
			return
		}
		visited[typ] = true
		for i := range typ.NumField() {
			field := typ.Field(i)
			key := typ.Name() + "." + field.Name
			seen[key] = true
			switch closedFields[key] {
			case 0:
				t.Errorf("%s is not classified: write it to the closed form or say why it is not in it", key)
			case fieldClosed, fieldTree:
				visit(field.Type)
			}
		}
	}
	visit(reflect.TypeFor[ActionGraph]())
	visit(reflect.TypeFor[StateGraph]())
	for key := range closedFields {
		if !seen[key] {
			t.Errorf("%s is classified and no record reachable from a graph has it", key)
		}
	}
}
