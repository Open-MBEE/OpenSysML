package ExtendedUsageDeclarations {
    metadata def M;
    part def T;
    part x : T;

    // An ExtendedUsage is `UsageExtensionKeyword+ Usage`, and every part of a
    // Usage's declaration is optional.
    #M <s> n;
    #M <t>;
    #M <u> typed : T;
    #M #M <v> twice;
    private #M <w> hidden;
    #M;
    #M { }
    #M : T;
    #M :> x;
    #M [1] : T;
    #M = 1;

    // A declaration may be its MultiplicityPart alone, with or without a keyword.
    ordered;
    nonunique;
    ordered nonunique;
    ordered : T;
    [2] ordered : T;
    ref ordered;
    part ordered;
    #M ordered;
    abstract #M ordered;
    private nonunique;

    enum def E {
        ordered;
        private nonunique;
        #M ordered nonunique;
    }

    part def D {
        abstract #M ordered;
        private ordered;
        private ordered nonunique;
        ordered;
        nonunique;
        ordered nonunique;
        ordered : T;
        [2] ordered : T;
        ref ordered;
        part ordered;
        #M ordered;
        #M <s> n;
        #M;
        #M { }
        #M [1] : T;
        #M = 1;
    }
    part def Owner {
        #M package Nested { }
    }
    action def Nodes {
        attribute v = 0;
        #M send x;
        #M assign v := 1;
        #M terminate;
        #M if true { }
        #M while true { }
        #M for i in (1, 2) { }
        #M loop { }
    }
}
