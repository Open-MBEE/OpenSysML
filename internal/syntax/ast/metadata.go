package ast

// DeclaredMetadata returns the prefix metadata a declaration is written with and
// the body whose metadata members annotate it (KerML 8.2.4 PrefixMetadataMember;
// SysML.xtext UsageExtensionKeyword on SubjectUsage and RequirementConstraintUsage).
// A document root's members annotate the root namespace, an annotation's body
// members annotate the annotation itself, a transition's or succession's body
// members annotate that edge, a control node's prefixes annotate its usage,
// and a dependency's body members the dependency.
// ok is false for a node that carries neither.
func DeclaredMetadata(node Node) (prefixes []*PrefixMetadata, body []Node, ok bool) {
	switch d := node.(type) {
	case *RootNamespace:
		return nil, d.Members, true
	case *PrefixMetadata:
		return nil, d.Body, true
	case *TransitionMember:
		return nil, d.Members, true
	case *SuccessionEdge:
		return nil, d.Members, true
	case *InitialNode:
		// A two-ended `first a then b { … }` is a succession whose UsageBody is its own; a `first a;` marker declares none.
		return nil, d.Members, d.Successor != nil
	case *ForkNode, *JoinNode, *MergeNode, *DecisionNode, *SendStatement, *AssignmentActionNode:
		return ActionNodePrefixes(d), NodeBodyMembers(d), true
	case *TerminateStatement, *IfActionNode, *WhileLoopActionNode:
		// These declare no body of their own to annotate from; only a user keyword annotates them.
		prefixes = ActionNodePrefixes(d)
		return prefixes, nil, len(prefixes) > 0
	case *Definition:
		return d.Prefixes, d.Members, true
	case *Usage:
		return d.Prefixes, UsageBodyMembers(d), true
	case *Package:
		return d.Prefixes, d.Members, true
	case *Namespace:
		return d.Prefixes, d.Members, true
	case *SubjectMember:
		return d.Prefixes, d.Body, true
	case *AssumeMember:
		return d.Prefixes, d.Body, true
	case *RequireMember:
		return d.Prefixes, d.Body, true
	case *Dependency:
		return d.Prefixes, d.Body, true
	default:
		return nil, nil, false
	}
}

// ActionNodePrefixes returns the user keywords written before an action node (`#M fork f;`,
// `#M send x;`; SysML.xtext ActionNodePrefix); nil for any other node.
func ActionNodePrefixes(node Node) []*PrefixMetadata {
	switch d := node.(type) {
	case *ForkNode:
		return d.Prefixes
	case *JoinNode:
		return d.Prefixes
	case *MergeNode:
		return d.Prefixes
	case *DecisionNode:
		return d.Prefixes
	case *SendStatement:
		return d.Prefixes
	case *AssignmentActionNode:
		return d.Prefixes
	case *TerminateStatement:
		return d.Prefixes
	case *IfActionNode:
		return d.Prefixes
	case *WhileLoopActionNode:
		return d.Prefixes
	}
	return nil
}

// ActionNodeStatement is the statement an action usage is written as (`action a assign x := y;`,
// SysML v2 §8.2.2.17 ActionNode), whatever comments are written before it; nil for any other usage.
func ActionNodeStatement(u *Usage) Node {
	if u.Kind != UsageAction || !u.IsActionNode {
		return nil
	}
	var statement Node
	for _, member := range u.Members {
		if m, ok := member.(*Membership); ok {
			member = m.Member
		}
		if _, ok := member.(*Comment); ok {
			continue
		}
		if statement != nil {
			return nil
		}
		statement = member
	}
	return statement
}

// UsageBodyMembers is the body a usage declares: its members, or those of the send or assignment
// statement an action node is written as (`action a assign x := y { … }`), whose body is the node's.
func UsageBodyMembers(u *Usage) []Node {
	switch s := ActionNodeStatement(u).(type) {
	case *SendStatement:
		return s.Members
	case *AssignmentActionNode:
		return s.Members
	}
	return u.Members
}
