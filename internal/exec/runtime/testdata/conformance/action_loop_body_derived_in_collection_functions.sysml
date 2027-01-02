// Each collection function reads a loop body's bound feature at its current value after the feature's
// source changed, through the body's name and unqualified, where its parameter is named as that source.
package test {
	private import ScalarValues::*;
	private import ControlFunctions::*;
	private import SequenceFunctions::*;

	action deriving {
		attribute n : Integer := 0;
		out attribute selectQualified : Integer := 0;
		out attribute selectUnqualified : Integer := 0;
		out attribute selectOneQualified : Integer := 0;
		out attribute selectOneUnqualified : Integer := 0;
		out attribute rejectQualified : Integer := 0;
		out attribute rejectUnqualified : Integer := 0;
		out attribute collectQualified : Integer := 0;
		out attribute collectUnqualified : Integer := 0;
		out attribute reduceQualified : Integer := 0;
		out attribute reduceUnqualified : Integer := 0;
		out attribute minimizeQualified : Integer := 0;
		out attribute minimizeUnqualified : Integer := 0;
		out attribute maximizeQualified : Integer := 0;
		out attribute maximizeUnqualified : Integer := 0;
		out attribute existsQualified : Integer := 0;
		out attribute existsUnqualified : Integer := 0;
		out attribute forAllQualified : Integer := 0;
		out attribute forAllUnqualified : Integer := 0;

		first start;
		then loop action selectBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign selectQualified := size((1, 2, 3)->select { in n; n <= selectBody.v });
			then assign n := 2;
			then assign selectUnqualified := size((1, 2, 3)->select { in n; n <= v });
		} until true;
		then loop action selectOneBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign selectOneQualified := (1, 2, 3)->selectOne { in n; n == selectOneBody.v };
			then assign n := 2;
			then assign selectOneUnqualified := (1, 2, 3)->selectOne { in n; n == v };
		} until true;
		then loop action rejectBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign rejectQualified := size((1, 2, 3)->reject { in n; n <= rejectBody.v });
			then assign n := 2;
			then assign rejectUnqualified := size((1, 2, 3)->reject { in n; n <= v });
		} until true;
		then loop action collectBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign collectQualified := (7..7)->collect { in n; n + collectBody.v };
			then assign n := 2;
			then assign collectUnqualified := (7..7)->collect { in n; n + v };
		} until true;
		then loop action reduceBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign reduceQualified := (7, 7)->reduce { in n; in m; n + m + reduceBody.v };
			then assign n := 2;
			then assign reduceUnqualified := (7, 7)->reduce { in n; in m; n + m + v };
		} until true;
		then loop action minimizeBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign minimizeQualified := (7, 8)->minimize { in n; n + minimizeBody.v };
			then assign n := 2;
			then assign minimizeUnqualified := (7, 8)->minimize { in n; n + v };
		} until true;
		then loop action maximizeBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign maximizeQualified := (7, 8)->maximize { in n; n + maximizeBody.v };
			then assign n := 2;
			then assign maximizeUnqualified := (7, 8)->maximize { in n; n + v };
		} until true;
		then loop action existsBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign existsQualified := if (7..8)->exists { in n; n == existsBody.v + 6 } ? existsBody.v else 0;
			then assign n := 2;
			then assign existsUnqualified := if (7..8)->exists { in n; n == v + 6 } ? v else 0;
		} until true;
		then loop action forAllBody {
			attribute v : Integer = n;
			assign n := 1;
			then assign forAllQualified := if (7..8)->forAll { in n; n > forAllBody.v + 4 } ? forAllBody.v else 0;
			then assign n := 2;
			then assign forAllUnqualified := if (7..8)->forAll { in n; n > v + 4 } ? v else 0;
		} until true;
		then done;
	}
}
