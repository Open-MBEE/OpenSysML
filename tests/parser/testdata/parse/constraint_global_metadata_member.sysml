package P {
	metadata def Tag { attribute id : String; }
	constraint def Positive {
		@$::P::Tag { id = "a"; }
		in x : Real;
		x > 0
	}
	constraint empty { @$::P::Tag { } }
	constraint c : Positive {
		@$::P::Tag;
	}
	constraint named { @ m : $::P::Tag { id = "m"; } }
	constraint short { @ <t> : $::P::Tag; }
	constraint typed { @ t typed by $::P::Tag; }
	constraint outer { @$::P::Tag about c; }
	constraint tagged { @$::P::Tag }
	constraint tagged2 { @$::P::Tag and true }
	constraint less { @$::P::Tag < x; }
	constraint tested { in x; x @ $::P::Tag }
	constraint tested2 { in x; x @ $::P::Tag; }
}
