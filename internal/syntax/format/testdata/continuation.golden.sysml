package Q {
    attribute t = "a" +
        "b";
    attribute u = 1 +
        2 +
        3;
    attribute v = 1
        + 2;
    attribute w = max(
        1,
        2);
    // a broken expression stays broken across a comment
    attribute x = "a" + // why
        "b";
    part def Wheel {
        doc /* a body ends its own declaration */
        attribute diameter;
    }
    comment about Wheel /* and so does this one */
    part def Hub {
        doc /* a doc body ends its element before a redefinition */
        :>> mass = 1;
        redefines diameter = 2;
    }
    // a clause keyword continues a statement as its symbol does
    part rim
        subsets parts;
    dependency
        from
            a,
            b
        to c;
    // operands broken under a clause keyword sit one level deeper than it
    #IdentifiedIn dependency
        from
            'ON3.1',
            'ON3.2'
        to S3;
    part hub
        subsets parts,
            wheels
        redefines mass; part rim2
        : Rim;
    comment
        about Hub /* broken before about */
    attribute ok = true
        and false;
    part def Rim {
        doc /* a note after the body does not hide it */ // note
        redefines mass = 1;
    }
    // a comment inside a statement does not end it
    attribute total = a /* first term */
        + b /* second term */
        + c;
    part p : A, /* the frame */
        B;
    part q /* the wheel */
        : A;
    part def Spoke {
        doc /* a comment element after a body ends as the body does */
        /* a second comment */
        redefines mass = 1;
        comment /* first */
        /* second */
        subsets parts;
        doc /* third */
        /* fourth */
        :>> dia = 2;
    }
}
