// A transition's effect is nothing, or the perform, accept, send or assignment
// declaration `do` introduces with no keyword of its own (SysML.xtext
// EffectBehaviorUsage).
package DeclaredTransitionEffects {
	action def Bump;
	attribute def Alert;

	state def S {
		attribute c : ScalarValues::Integer := 0;
		action bump : Bump;
		state idle;
		state alerting;

		transition first idle do then alerting;
		transition first alerting do bump then idle;
		transition first idle do bump { } then alerting;
		transition first alerting do accept Alert then idle;
		transition first idle accept Alert do then alerting { }
	}
}
