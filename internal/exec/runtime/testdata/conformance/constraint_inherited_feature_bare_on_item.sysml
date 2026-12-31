// A constraint is an occurrence and a performance, so it inherits
// `suboccurrences` and `subperformances`: read bare, each is the constraint's
// own feature (KerML §8.2.3.5 name resolution), which holds nothing here, while
// `this.suboccurrences` is the enclosing object's.
package test {
    private import SequenceFunctions::size;

    item def Crate {
        item lid;
        item base;

        assert constraint own {
            size(suboccurrences) == 0 and size(subperformances) == 0
            and size(this.suboccurrences) == 2
        }
    }
}
