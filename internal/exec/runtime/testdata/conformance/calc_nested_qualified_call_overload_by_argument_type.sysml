// A qualified call written as another call's argument is selected among every
// declaration of its name under its qualifier, as it is when written on its own.
package test {
	private import ScalarValues::*;
	package L {
		calc def f { in x : Integer; return : Integer = x + 1; }
		calc def f { in x : String; return : Integer = 100; }
	}
	calc def g { in x : Integer; return : Integer = x * 2; }
	calc def g { in x : String; return : Integer = 7; }
	part def Probe {
		attribute direct = L::f("a");
		attribute nested = g(L::f("a"));
	}
}
