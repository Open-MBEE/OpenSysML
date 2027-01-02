package export_test

import "testing"

const exposeWithBody = `package Car {
    metadata def Reviewed;
    part def Automobile;
    view v {
        expose Car::* {
            doc /* everything in the package */
            @Reviewed;
        }
        expose Automobile {
        }
        expose Automobile;
    }
}
`

// The annotations in an expose's body are elements of the graph, not only its source text.
func TestExposeBodyRoundTripsWithoutSourceText(t *testing.T) {
	t.Parallel()
	back := toNotation(t, withoutTriples(t, idTurtle(t, exposeWithBody), "sysx:sourceText"))
	if back != exposeWithBody {
		t.Errorf("round trip changed the notation:\n--- want ---\n%s--- got ---\n%s", exposeWithBody, back)
	}
}
