// Invalid: A view may have at most one view rendering, owned or inherited (SysML 8.3.26.11 ViewUsage; pilot validateViewUsageOnlyOneRendering).
package ViewInheritsTwoRenderings {
    rendering r1;
    rendering r2;
    view def A { render r1; }
    view def B { render r2; }
    view b : B;
    view c : A :> b;
}
