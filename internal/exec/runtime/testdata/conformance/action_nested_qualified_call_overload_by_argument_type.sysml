package L {
	private import ScalarValues::*;
	calc def f { in x : Integer; return : Integer = 100; }
	calc def f { in x : String; return : Integer = 200; }
}
package test {
	private import ScalarValues::*;
	package M {
		calc def f { in x : Integer; return : Integer = 300; }
	}
	calc def g { in v : Integer; return : Integer = v; }
	calc def g { in v : String; return : Integer = 999; }
	action a {
		out attribute r : Integer := 0;
		out attribute one : Integer := 0;
		assign r := g(L::f("a"));
		then assign one := g(M::f(1));
	}
}
