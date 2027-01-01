// A constraint checked about no object reads a feature the enclosing type's own
// features subset as what they hold, the way `this.<feature>` reads it: by
// nesting, a part in a part is one of its `subparts` (SysML v2
// checkPartUsageSubpartSpecialization); by declaration, what `subsets` it. Read bare,
// neither is the empty sequence.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    part def Rack {
        part shelves[0..*];
        part upper subsets shelves;
        part lower subsets shelves;
        part door;
        attribute sizes : Integer[0..*];
        attribute width : Integer subsets sizes = 4;

        assert constraint counted {
            size(subparts) == 3 and size(subparts) == size(this.subparts)
            and size(shelves) == 2 and sizes == 4
        }
    }
}
