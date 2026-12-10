package HeaderCrossing {
	part def External;
	part def Other;
	part def System {
		part a : External;
		part b : Other;
		part c {
			part d : External;
		}
	}
}
