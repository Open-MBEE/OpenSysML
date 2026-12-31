package format

import (
	"errors"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"testing"
)

// TestCanonicalSpacing pins the one spacing style: what the author typed
// between two tokens on a line does not survive, in either direction.
func TestCanonicalSpacing(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"brace", "package F{}\n", "package F {}\n"},
		{"typing", "part x:A;\npart y :A;\npart z: A;\n", "part x : A;\npart y : A;\npart z : A;\n"},
		{"anonymous typing", "part :A;\n", "part : A;\n"},
		{"relationships", "part def A:>B;\npart a:>>b::>c;\n", "part def A :> B;\npart a :>> b ::> c;\n"},
		{"value", "attribute x:Real=1+2*(3);\nattribute y:=x ;\n", "attribute x : Real = 1 + 2 * (3);\nattribute y := x;\n"},
		{"comparison", "attribute b=x<y and y>=z;\n", "attribute b = x < y and y >= z;\n"},
		{"prefix operators", "attribute a = - 1 - - 2 + + x;\nattribute n = not  x;\n", "attribute a = -1 - -2 + +x;\nattribute n = not x;\n"},
		{"prefix after open", "attribute a = f( - 1, -x);\n", "attribute a = f(-1, -x);\n"},
		{"short name", "part def < a > A;\npart <b>c;\npart def<d>;\n", "part def <a> A;\npart <b> c;\npart def <d>;\n"},
		{"short name and multiplicity", "part <w> [4];\n", "part <w>[4];\n"},
		{"multiplicity", "part w : Wheel [4];\npart v [0 .. *] : V;\nend [1] part e;\n", "part w : Wheel[4];\npart v[0..*] : V;\nend [1] part e;\n"},
		{"import", "import Q :: *;\nimport R::** ;\nimport S::*[@M];\n", "import Q::*;\nimport R::**;\nimport S::*[@M];\n"},
		{"qualified and chained", "attribute q = A :: b . c;\n", "attribute q = A::b.c;\n"},
		{"invocation", "attribute s = f (x ,y) -> size ( );\n", "attribute s = f(x, y)->size();\n"},
		{"keyword before paren", "attribute c = if(x) ? 1 else 2;\n", "attribute c = if (x) ? 1 else 2;\n"},
		{"index", "attribute i = xs # (1) + ys#( 2 );\n", "attribute i = xs#(1) + ys#(2);\n"},
		{"metadata", "part p {@ M;}\n# m part q;\nfilter @ Safety;\n", "part p { @M; }\n#m part q;\nfilter @Safety;\n"},
		{"conjugation", "port p : ~ P;\n", "port p : ~P;\n"},
		{"unit", "attribute g = 9.81[m / s ^ 2];\nattribute m = 2 [kg*m];\n", "attribute g = 9.81 [m/s^2];\nattribute m = 2 [kg*m];\n"},
		{"unit ends", "attribute a = 1 [m*m]*2/x#(1);\n", "attribute a = 1 [m*m] * 2 / x#(1);\n"},
		{"unit after an expression", "attribute r = h*tan(a)[mm]+x[m];\n", "attribute r = h * tan(a) [mm] + x [m];\n"},
		{"power", "attribute p = f / l ^ 2 + s ^ -1 + a ** b;\n", "attribute p = f / l^2 + s^-1 + a**b;\n"},
		{"select and collect", "attribute k = xs.{in x; x}+ys.?{in y; y};\n", "attribute k = xs.{ in x; x } + ys.?{ in y; y };\n"},
		{"body expression", "attribute v = xs->collect{in x;x+1};\n", "attribute v = xs->collect { in x; x + 1 };\n"},
		{"global scope", "part p : $ :: A;\n", "part p : $::A;\n"},
		{"runs of spaces", "part   def    A   ;\n", "part def A;\n"},
		{"else", "action a { if x {}else{} }\n", "action a { if x {} else {} }\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := format(t, tc.src)
			if got != tc.want {
				t.Fatalf("got:  %q\nwant: %q", got, tc.want)
			}
			if again := format(t, got); again != got {
				t.Fatalf("second pass changed %q to %q", got, again)
			}
		})
	}
}

// A comment keeps the gap it was written with, on either side.
func TestSpacingLeavesCommentsAsWritten(t *testing.T) {
	src := "part a;// note\npart b;  /* c */\npart/* d */e : /* f */ T;\n"
	want := "part a;// note\npart b; /* c */\npart/* d */e : /* f */ T;\n"
	if got := format(t, src); got != want {
		t.Fatalf("got:  %q\nwant: %q", got, want)
	}
}

// A space is kept where closing the gap would run two tokens into others.
func TestSpacingNeverMergesTokens(t *testing.T) {
	for _, src := range []string{
		"attribute r = 1. .2;\n",
		"attribute s = a. .b;\n",
		"attribute u = x : : y;\n",
	} {
		got, err := Source("t.sysml", []byte(src), DefaultOptions)
		if errors.Is(err, ErrNotIdempotent) {
			t.Errorf("%q: the token stream changed", src)
		}
		if again, _ := Source("t.sysml", got, DefaultOptions); string(again) != string(got) {
			t.Errorf("%q: second pass changed %q to %q", src, got, again)
		}
	}
}

// In a file with syntax errors the tokens the parser skipped keep their spacing, since nothing says whether
// a `-` there negates or subtracts; the rest of the file is still canonical.
func TestSpacingInBrokenFile(t *testing.T) {
	src := "part def A{ attribute x:Real=-1; }\n= -1 -  2 <a> b<c;\npart def B{}\n"
	want := "part def A { attribute x : Real = -1; }\n= -1 - 2 <a> b<c;\npart def B {}\n"
	if got := format(t, src); got != want {
		t.Fatalf("got:  %q\nwant: %q", got, want)
	}
}

// A syntax error elsewhere leaves what the parser did read canonical, a unit's `[` included.
func TestSpacingBesideUnrelatedSyntaxError(t *testing.T) {
	src := "part def P {\n    attribute a = 1+2;\n    attribute b = 3-4;\n    attribute c = 5<6;\n" +
		"    attribute d = 7>8;\n    attribute e = 9.81[m];\n    part ?? ?;\n}\n"
	want := "part def P {\n    attribute a = 1 + 2;\n    attribute b = 3 - 4;\n    attribute c = 5 < 6;\n" +
		"    attribute d = 7 > 8;\n    attribute e = 9.81 [m];\n    part ?? ?;\n}\n"
	got, err := Source("broken.sysml", []byte(src), DefaultOptions)
	if err != nil || string(got) != want {
		t.Fatalf("got:  %q, %v\nwant: %q", got, err, want)
	}
}

// LineEnding rewrites every line ending, and NoFinalNewline ends the result at
// its last token unless that is a line comment, which only a line ending closes.
func TestLineEndingAndFinalNewline(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
		opts            Options
	}{
		{"crlf", "package P {\n    part x;\n}\n", "package P {\r\n    part x;\r\n}\r\n", Options{LineEnding: "\r\n"}},
		{"lf", "package P {\r\n    part x;\r\n}\r\n", "package P {\n    part x;\n}\n", Options{LineEnding: "\n"}},
		{"no final newline", "package P {}\n\n", "package P {}", Options{NoFinalNewline: true}},
		{"line comment keeps its ending", "package P {} // end\n", "package P {} // end\n", Options{NoFinalNewline: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Source("t.sysml", []byte(tc.src), tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			again, err := Source("t.sysml", got, tc.opts)
			if err != nil || string(again) != tc.want {
				t.Fatalf("second pass %q, %v", again, err)
			}
		})
	}
}

// Words the author wrote as one stay as one: only a file with a syntax error
// holds them, and a save writes such a file as it stands.
func TestKeepsAdjacentWords(t *testing.T) {
	const src = "package P { part x; }\npart y : 3x;\n"
	got, err := Source("t.sysml", []byte(src), DefaultOptions)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != src {
		t.Fatalf("got %q, want %q", got, src)
	}
}

// A syntax error elsewhere does not stop an expression the parser did read
// from being spaced, and a KerML document is read as KerML whatever its name.
func TestSpacesReadOperatorsInABrokenFile(t *testing.T) {
	got, err := Source("t.sysml", []byte("attribute a = b-c<d;\npart def ;;\n"), DefaultOptions)
	if err != nil {
		t.Fatal(err)
	}
	if want := "attribute a = b - c < d;\npart def;;\n"; string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	got, err = SourceOfKind("<content>", []byte("feature x = - 1;\nvar y = - 2;\n"), source.KindKerML, DefaultOptions)
	if err != nil {
		t.Fatal(err)
	}
	if want := "feature x = -1;\nvar y = -2;\n"; string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
