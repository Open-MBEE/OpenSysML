// A calculation's loop reads a binding its named body declares in `until`.
package test {
	private import ScalarValues::*;
	calc counted {
		attribute i : Integer = 0;
		loop action counting {
			assign i := i + 1;
			attribute square : Integer = i * i;
		} until counting.square >= 10;
		return : Integer = i;
	}
}
