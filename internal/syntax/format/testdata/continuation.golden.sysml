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
    comment
        about Hub /* broken before about */
    attribute ok = true
        and false;
}
