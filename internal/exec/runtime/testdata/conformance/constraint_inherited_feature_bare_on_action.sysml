// A constraint is an occurrence and a performance, so it inherits
// `suboccurrences` and `subperformances`: read bare, each is the constraint's
// own feature (KerML §8.2.3.5 name resolution), which holds nothing here, while
// `this.suboccurrences` is the enclosing object's.
package test {
    private import SequenceFunctions::size;

    part def Line {
        action job {
            action work;
            action rest;

            assert constraint own {
                size(suboccurrences) == 0 and size(subperformances) == 0
                and size(this.suboccurrences) == 1
            }
        }
    }
}
