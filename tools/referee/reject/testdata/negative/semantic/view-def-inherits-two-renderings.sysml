// Invalid: A view definition may have at most one view rendering, owned or inherited (SysML 8.3.26.7 ViewDefinition; pilot validateViewDefinitionOnlyOnvViewRendering).
package ViewDefInheritsTwoRenderings {
    rendering r1;
    rendering r2;
    view def A { render r1; }
    view def B { render r2; }
    view def C :> A, B;
}
