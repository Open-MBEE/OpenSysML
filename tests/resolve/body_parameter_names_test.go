package resolve_test

import "testing"

// bodyParameterModel declares src in an action definition A of a package P, ahead of the aliases.
func bodyParameterModel(action, aliases string) string {
	return "package P {\n\taction def A {\n\t\tattribute ended;\n\t\t" + action + "\n\t}\n\t" + aliases + "\n}"
}

// A loop's body written as an action is a parameter the loop owns (SysML v2 §8.2.2.17
// ActionBodyParameterMember), so its name is a member of the loop's.
func TestLoopBodyWrittenAsAnActionResolvesByQualifiedName(t *testing.T) {
	wantUnresolved(t, bodyParameterModel(
		`action iterate loop action cycle { action test; } until ended;`,
		`alias a for A::iterate::cycle; alias wrong for A::iterate::other;`,
	), "A::iterate::other")
}

func TestWhileBodyWrittenAsAnActionResolvesByQualifiedName(t *testing.T) {
	wantUnresolved(t, bodyParameterModel(
		`action w while not ended action wb { action t; }`,
		`alias a for A::w::wb; alias wrong for A::w::other;`,
	), "A::w::other")
}

func TestForBodyWrittenAsAnActionResolvesByQualifiedName(t *testing.T) {
	wantUnresolved(t, bodyParameterModel(
		`action each for x in (1, 2) action fb { action t; attribute seen = x; }`,
		`alias a for A::each::fb; alias wrong for A::each::other;`,
	), "A::each::other")
}

func TestThenBranchWrittenAsAnActionResolvesByQualifiedName(t *testing.T) {
	wantUnresolved(t, bodyParameterModel(
		`action choose if ended action yes { action t; } else { action hidden; }`,
		`alias a for A::choose::yes; alias wrong for A::choose::other; alias block for A::choose::hidden;`,
	), "A::choose::hidden", "A::choose::other")
}

func TestElseBranchWrittenAsAnActionResolvesByQualifiedName(t *testing.T) {
	wantUnresolved(t, bodyParameterModel(
		`action choose if ended { action hidden; } else action no { action t; }`,
		`alias a for A::choose::no; alias wrong for A::choose::other; alias block for A::choose::hidden;`,
	), "A::choose::hidden", "A::choose::other")
}

// What a body written as an action declares is a member of that action, at any depth.
func TestMemberOfABodyWrittenAsAnActionResolvesByQualifiedName(t *testing.T) {
	wantUnresolved(t, bodyParameterModel(
		`action iterate loop action cycle { action inner loop action leaf { action deep; } until ended; } until ended;
		action choose if ended action yes { action t; } else action no { action u; }`,
		`alias a for A::iterate::cycle::inner; alias b for A::iterate::cycle::inner::leaf::deep;
		alias c for A::choose::yes::t; alias d for A::choose::no::u;
		alias wrong for A::iterate::cycle::other; alias deepWrong for A::iterate::cycle::inner::leaf::other;`,
	), "A::iterate::cycle::inner::leaf::other", "A::iterate::cycle::other")
}

// A body written as an action is a feature of its loop or conditional: a chain reaches it, a usage
// of the definition inherits it, and the loop's own condition still names it.
func TestBodyWrittenAsAnActionIsAFeatureOfItsAction(t *testing.T) {
	wantUnresolved(t, bodyParameterModel(
		`action iterate loop action cycle { attribute done; } until cycle.done;
		action choose if ended action yes { action t; } else action no { action u; }
		succession first iterate.cycle then choose.yes;`,
		`action a : A; alias viaUsage for a::iterate::cycle; alias viaBranch for a::choose::no::u;`,
	))
}

// A `{ … }` body is an action no name reaches, and the `if` after an `else` owns its own branches.
func TestBlockBodyAndElseIfBranchesStayUnnamed(t *testing.T) {
	wantUnresolved(t, bodyParameterModel(
		`action block loop { action hidden; } until ended;
		action each for x in (1, 2) { action hidden; }
		action chain if ended action yes { } else if not ended action maybe { } else action no { }`,
		`alias a for A::block::hidden; alias b for A::each::hidden; alias c for A::chain::yes;
		alias d for A::chain::maybe; alias e for A::chain::no;`,
	), "A::block::hidden", "A::chain::maybe", "A::chain::no", "A::each::hidden")
}
