package Links {
	private import DocumentQueries::*;
	part def Report :> Document {
		:>> title = "Links";
		rep language "markdown" /* [Script](javascript:alert(1)) [Data](data:text/html,test) [Web](https://example.test/) [Local](report.html) */
	}
}
