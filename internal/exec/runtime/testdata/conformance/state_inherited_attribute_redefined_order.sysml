package test {
	state def Base {
		attribute a default = 1;
		attribute b default = a + 1;
	}
	state def Machine :> Base {
		attribute :>> a default = 5;
		entry; then s;
		state s;
	}
}
