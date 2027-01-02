package P {
	private import ScalarValues::*;
	calc def orig { in x : Integer; return : Integer = x + 10; }
	alias myAlias for orig;
}
package App {
	private import ScalarValues::*;
	public import P::myAlias;
	calc def g { in v : String; return : Integer = 999; }
	calc def g { in v : Integer; return : Integer = v; }
}
package test {
	private import ScalarValues::*;
	action a {
		out attribute r : Integer := 0;
		assign r := App::g(App::myAlias(5));
	}
}
