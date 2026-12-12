// `.metadata` answers the annotations an element owns in textual order, then its
// reflective metaobject; a `metadata … about` usage written before or after the
// element is owned where it is written and is not among them (KerML 8.3.4.8.15).
package early {
    metadata test::Review about test::seatBelt {
        reviewer = "ops";
    }
}

package test {
    private import ScalarValues::*;

    metadata def Review {
        attribute reviewer : String = "nobody";
    }

    metadata def Safety {
        attribute level : Integer = 2;
    }

    part def Vehicle;

    part seatBelt : Vehicle {
        @Safety {
            level = 4;
        }
        @Review;
    }

    part def Report {
        attribute annotations [*] = seatBelt.metadata;
        attribute level = seatBelt.metadata#(1).level;
        attribute inlineReviewer = seatBelt.metadata#(2).reviewer;
    }
}

package late {
    metadata test::Review about test::seatBelt {
        reviewer = "qa";
    }
}
