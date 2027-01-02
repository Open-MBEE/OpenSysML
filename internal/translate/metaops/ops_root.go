package metaops

import (
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const (
	visibilityPublic    = "public"
	visibilityProtected = "protected"
	visibilityPrivate   = "private"
)

func init() {
	// KerML 8.3.2.1.2 Element.
	define("Element", "effectiveName", func(c *call, self Element, _ Arguments) []Value {
		return text(c.text(self, "declaredName"))
	})
	define("Element", "effectiveShortName", func(c *call, self Element, _ Arguments) []Value {
		return text(c.text(self, "declaredShortName"))
	})
	define("Element", "escapedName", func(c *call, self Element, _ Arguments) []Value {
		name, ok := c.text(self, "name")
		if !ok {
			if name, ok = c.text(self, "shortName"); !ok {
				return nil
			}
		}
		return textOf(identity.EscapeName(name))
	})
	define("Element", "libraryNamespace", func(c *call, self Element, _ Arguments) []Value {
		if relationship, ok := c.element(self, "owningRelationship"); ok {
			return c.invoke(relationship, "libraryNamespace", nil)
		}
		return nil
	})
	define("Element", "path", elementPath)

	// KerML 8.3.2.1.3 Relationship.
	define("Relationship", "libraryNamespace", func(c *call, self Element, _ Arguments) []Value {
		if owner, ok := c.element(self, "owningRelatedElement"); ok {
			return c.invoke(owner, "libraryNamespace", nil)
		}
		if relationship, ok := c.element(self, "owningRelationship"); ok {
			return c.invoke(relationship, "libraryNamespace", nil)
		}
		return nil
	})
	define("Relationship", "path", relationshipPath)

	// KerML 8.3.2.4.6 OwningMembership.
	define("OwningMembership", "path", func(c *call, self Element, _ Arguments) []Value {
		if owned, ok := c.element(self, "ownedMemberElement"); ok {
			if name, ok := c.text(owned, "qualifiedName"); ok {
				return textOf(name + "/owningMembership")
			}
		}
		return relationshipPath(c, self, nil)
	})

	// KerML 8.3.2.4.2 Membership.
	define("Membership", "isDistinguishableFrom", func(c *call, self Element, a Arguments) []Value {
		other, ok := a.element("other")
		if !ok {
			return c.unsupported("isDistinguishableFrom needs the other Membership")
		}
		mine, hasMine := c.element(self, "memberElement")
		theirs, hasTheirs := c.element(other, "memberElement")
		if !hasMine || !hasTheirs {
			return c.unsupported("a Membership without a memberElement cannot be distinguished")
		}
		if !isKind(mine, theirs.Metaclass) && !isKind(theirs, mine.Metaclass) {
			return flagOf(true)
		}
		otherShort, hasOtherShort := c.text(other, "memberShortName")
		otherName, hasOtherName := c.text(other, "memberName")
		distinct := func(property string) bool {
			name, ok := c.text(self, property)
			return !ok || !(hasOtherShort && name == otherShort) && !(hasOtherName && name == otherName)
		}
		return flagOf(distinct("memberShortName") && distinct("memberName"))
	})

	// KerML 8.3.2.4.1 Import and its kinds.
	define("Import", "importedMemberships", func(c *call, self Element, _ Arguments) []Value {
		return c.unsupported("%s is neither a MembershipImport nor a NamespaceImport", self.Metaclass)
	})
	define("MembershipImport", "importedMemberships", func(c *call, self Element, a Arguments) []Value {
		membership, ok := c.element(self, "importedMembership")
		if !ok {
			return nil
		}
		imported, ok := c.element(self, "importedElement")
		excluded := a.elements("excluded")
		if !c.flag(self, "isRecursive") || !ok || !isKind(imported, "Namespace") || c.excludes(excluded, imported) {
			return one(membership)
		}
		visible := c.elementsOp(imported, "visibleMemberships",
			args("excluded", excluded, "isRecursive", true, "includeAll", c.flag(self, "isImportAll")))
		return valuesOf(union([]Element{membership}, visible))
	})
	define("NamespaceImport", "importedMemberships", func(c *call, self Element, a Arguments) []Value {
		namespace, ok := c.element(self, "importedNamespace")
		excluded := a.elements("excluded")
		if !ok || c.excludes(excluded, namespace) {
			return nil
		}
		return c.invoke(namespace, "visibleMemberships",
			args("excluded", excluded, "isRecursive", c.flag(self, "isRecursive"), "includeAll", c.flag(self, "isImportAll")))
	})

	// KerML 8.3.2.4.5 Namespace.
	define("Namespace", "importedMemberships", func(c *call, self Element, a Arguments) []Value {
		return valuesOf(c.importedMemberships(self, c.elements(self, "ownedImport"), a.elements("excluded")))
	})
	define("Namespace", "membershipsOfVisibility", func(c *call, self Element, a Arguments) []Value {
		visibility, stated := a.text("visibility")
		visible := func(element Element) bool {
			if !stated {
				return true
			}
			have, _ := c.text(element, "visibility")
			return have == visibility
		}
		var owned, imports []Element
		for _, membership := range c.elements(self, "ownedMembership") {
			if visible(membership) {
				owned = append(owned, membership)
			}
		}
		for _, imp := range c.elements(self, "ownedImport") {
			if visible(imp) {
				imports = append(imports, imp)
			}
		}
		return valuesOf(union(owned, c.importedMemberships(self, imports, a.elements("excluded"))))
	})
	define("Namespace", "namesOf", func(c *call, self Element, a Arguments) []Value {
		element, ok := a.element("element")
		if !ok {
			return nil
		}
		var names []string
		add := func(name string, ok bool) {
			if ok && !containsString(names, name) {
				names = append(names, name)
			}
		}
		var memberships []Element
		for _, membership := range c.elements(self, "membership") {
			if member, ok := c.element(membership, "memberElement"); ok && member.ID == element.ID {
				memberships = append(memberships, membership)
			}
		}
		for _, membership := range memberships {
			add(c.text(membership, "memberShortName"))
		}
		for _, membership := range memberships {
			add(c.text(membership, "memberName"))
		}
		out := make([]Value, 0, len(names))
		for _, name := range names {
			out = append(out, Value{Kind: StringKind, String: name})
		}
		return out
	})
	define("Namespace", "qualificationOf", func(c *call, _ Element, a Arguments) []Value {
		segments, ok := c.segments(a)
		if !ok || len(segments) < 2 {
			return nil
		}
		return textOf(joinSegments(segments[:len(segments)-1]))
	})
	define("Namespace", "unqualifiedNameOf", func(c *call, _ Element, a Arguments) []Value {
		segments, ok := c.segments(a)
		if !ok {
			return nil
		}
		return textOf(segments[len(segments)-1])
	})
	define("Namespace", "resolve", func(c *call, self Element, a Arguments) []Value {
		segments, ok := c.segments(a)
		if !ok {
			return nil
		}
		return optional(c.resolve(self, segments))
	})
	define("Namespace", "resolveGlobal", func(c *call, _ Element, a Arguments) []Value {
		name, _ := a.text("qualifiedName")
		return optional(c.resolveGlobal(name))
	})
	define("Namespace", "resolveLocal", func(c *call, self Element, a Arguments) []Value {
		name, _ := a.text("name")
		return optional(c.resolveLocal(self, name))
	})
	define("Namespace", "resolveVisible", func(c *call, self Element, a Arguments) []Value {
		name, _ := a.text("name")
		return optional(c.resolveVisible(self, name))
	})
	define("Namespace", "visibilityOf", func(c *call, self Element, a Arguments) []Value {
		membership, ok := a.element("mem")
		if !ok {
			return c.unsupported("visibilityOf needs a Membership")
		}
		if includes(c.elements(self, "importedMembership"), membership) {
			for _, imp := range c.elements(self, "ownedImport") {
				if includes(c.elementsOp(imp, "importedMemberships", nil), membership) {
					return enum(c.text(imp, "visibility"))
				}
			}
		}
		if includes(c.elements(self, "membership"), membership) {
			return enum(c.text(membership, "visibility"))
		}
		return enum(visibilityPrivate, true)
	})
	define("Namespace", "visibleMemberships", namespaceVisibleMemberships)
}

func containsString(in []string, value string) bool {
	for _, have := range in {
		if have == value {
			return true
		}
	}
	return false
}

func elementPath(c *call, self Element, _ Arguments) []Value {
	if name, ok := c.text(self, "qualifiedName"); ok {
		return textOf(name)
	}
	relationship, ok := c.element(self, "owningRelationship")
	if !ok {
		return textOf("")
	}
	return c.positionPath(self, relationship, "ownedRelatedElement")
}

func relationshipPath(c *call, self Element, _ Arguments) []Value {
	if _, owned := c.element(self, "owningRelationship"); !owned {
		if owner, ok := c.element(self, "owningRelatedElement"); ok {
			return c.positionPath(self, owner, "ownedRelationship")
		}
	}
	return elementPath(c, self, nil)
}

// positionPath is the owner's path, then '/' and self's 1-based position in the owner's list.
func (c *call) positionPath(self, owner Element, list string) []Value {
	base, _ := c.textOp(owner, "path", nil)
	for i, owned := range c.elements(owner, list) {
		if owned.ID == self.ID {
			return textOf(base + "/" + strconv.Itoa(i+1))
		}
	}
	return c.unsupported("%s is not among the %s of %s", describe(self), list, describe(owner))
}

// importedMemberships is Namespace::importedMemberships over some of the namespace's imports.
func (c *call) importedMemberships(self Element, imports, excluded []Element) []Element {
	excluding := union(excluded, []Element{self})
	var out []Element
	for _, imp := range imports {
		out = append(out, c.elementsOp(imp, "importedMemberships", args("excluded", excluding))...)
	}
	return unique(out)
}

func namespaceVisibleMemberships(c *call, self Element, a Arguments) []Value {
	excluded, includeAll := a.elements("excluded"), a.flag("includeAll")
	of := args("excluded", excluded)
	if !includeAll {
		of["visibility"] = enum(visibilityPublic, true)
	}
	visible := c.elementsOp(self, "membershipsOfVisibility", of)
	if !a.flag("isRecursive") {
		return valuesOf(visible)
	}
	nested := args("excluded", union(excluded, []Element{self}), "isRecursive", true, "includeAll", includeAll)
	for _, member := range selectKind(c.elements(self, "ownedMember"), "Namespace") {
		if !includeAll {
			membership, ok := c.element(member, "owningMembership")
			if visibility, _ := c.text(membership, "visibility"); !ok || visibility != visibilityPublic {
				continue
			}
		}
		visible = append(visible, c.elementsOp(member, "visibleMemberships", nested)...)
	}
	return valuesOf(unique(visible))
}

// segments reads the qualified name argument of a Namespace operation into its names.
func (c *call) segments(a Arguments) ([]string, bool) {
	name, _ := a.text("qualifiedName")
	segments, ok := source.QualifiedNameSegments(strings.TrimSpace(name))
	if !ok || len(segments) == 0 {
		c.fail(invalidName(name))
		return nil, false
	}
	return segments, true
}

func invalidName(name string) error {
	return &argumentError{message: strconv.Quote(name) + " is not a qualified name of the KerML textual notation"}
}

type argumentError struct{ message string }

func (e *argumentError) Error() string { return "invalid argument: " + e.message }
func (e *argumentError) Unwrap() error { return ErrInvalidArgument }

func joinSegments(segments []string) string {
	escaped := make([]string, len(segments))
	for i, segment := range segments {
		escaped[i] = identity.EscapeName(segment)
	}
	return strings.Join(escaped, "::")
}

func (c *call) resolveGlobal(qualifiedName string) (Element, bool) {
	if c.err != nil {
		return Element{}, false
	}
	membership, found, err := c.model.ResolveGlobal(qualifiedName)
	if err != nil {
		c.unsupported("%s is not resolved in the global namespace: %v", qualifiedName, err)
		return Element{}, false
	}
	return membership, found
}

// globalMember is the memberElement a qualified name resolves to in the global namespace.
func (c *call) globalMember(qualifiedName string) (Element, bool) {
	membership, ok := c.resolveGlobal(qualifiedName)
	if !ok {
		return Element{}, false
	}
	return c.element(membership, "memberElement")
}

func (c *call) named(memberships []Element, name string) (Element, bool) {
	for _, membership := range memberships {
		if short, ok := c.text(membership, "memberShortName"); ok && short == name {
			return membership, true
		}
		if long, ok := c.text(membership, "memberName"); ok && long == name {
			return membership, true
		}
	}
	return Element{}, false
}

func (c *call) resolveLocal(self Element, name string) (Element, bool) {
	for range maxDepth {
		owner, ok := c.element(self, "owningNamespace")
		if !ok {
			return c.resolveGlobal(identity.EscapeName(name))
		}
		if membership, ok := c.named(c.elements(self, "membership"), name); ok {
			return membership, true
		}
		self = owner
	}
	c.unsupported("the namespaces around the element nest deeper than %d", maxDepth)
	return Element{}, false
}

func (c *call) resolveVisible(self Element, name string) (Element, bool) {
	visible := c.elementsOp(self, "visibleMemberships", args("isRecursive", false, "includeAll", false))
	return c.named(visible, name)
}

func (c *call) resolve(self Element, segments []string) (Element, bool) {
	var membership Element
	var ok bool
	rest := segments[1:]
	if len(segments) > 1 && segments[0] == "$" {
		membership, ok = c.resolveGlobal(identity.EscapeName(segments[1]))
		rest = segments[2:]
	} else {
		membership, ok = c.resolveLocal(self, segments[0])
	}
	// One step per segment rather than one frame: a name is as long as its caller makes it.
	for _, name := range rest {
		if !ok {
			return Element{}, false
		}
		namespace, found := c.element(membership, "memberElement")
		if !found || !isKind(namespace, "Namespace") {
			return Element{}, false
		}
		membership, ok = c.resolveVisible(namespace, name)
	}
	return membership, ok
}
