package test {
	state def Base {
		attribute a default = 1;
		attribute b default = a + 1;
	}
	state def Machine :> Base {
		attribute c default = 7;
		attribute :>> a default = c;
		entry; then s;
		state s;
	}
}
