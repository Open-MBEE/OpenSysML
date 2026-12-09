namespace OpenMBEE.OpenSysML;

/// <summary>
/// How a rendering draws the actors and subjects of cases, as <c>sysml -render-roles</c> chooses them.
/// </summary>
public enum RenderViewRoles
{
    /// <summary>Each role of each case as a node of its own, as the notation draws them; the default.</summary>
    Separate,

    /// <summary>The actors, and the subjects, that have the same name and type in several cases as one node associated with each of them.</summary>
    Shared,
}
