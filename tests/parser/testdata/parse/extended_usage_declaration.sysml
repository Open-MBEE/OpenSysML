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

    part def D {
        #M <s> n;
        #M;
        #M { }
        #M [1] : T;
        #M = 1;
    }
}
