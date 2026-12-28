package ThenAfterFirstThen {
	action def Step;

	// `first c then j;` is a succession (SysML v2 §7.13.5), with `succession` written or
	// not, and a succession is no occurrence a `then` sequences from (§7.17.4): each
	// `then` here runs from `j`.
	action def Bare {
		action c : Step;
		action j : Step;
		first c then j;
		then action d : Step;
	}

	action def Keyword {
		action c : Step;
		action j : Step;
		succession first c then j;
		then action d : Step;
	}

	action def IntoAJoin {
		first start;
		then fork f;
		then b;
		then c;
		action b : Step;
		action c : Step;
		join j;
		first b then j;
		first c then j;
		then action d : Step;
	}

	// The one-ended `first` marks an occurrence, so a `then` runs from it.
	action def Marker {
		action c : Step;
		action j : Step;
		first c;
		then j;
	}
}
