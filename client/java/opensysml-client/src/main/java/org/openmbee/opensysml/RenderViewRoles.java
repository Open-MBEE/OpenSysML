package org.openmbee.opensysml;

/** How the renderer draws the actors and subjects of cases. */
public enum RenderViewRoles {
  /** Each role of each case as a node of its own, as the notation draws them. */
  SEPARATE(""),
  /**
   * The actors, and the subjects, that have the same name and type in several cases as one node
   * associated with each of them.
   */
  SHARED("shared");

  private final String wireName;

  RenderViewRoles(String wireName) {
    this.wireName = wireName;
  }

  String wireName() {
    return wireName;
  }
}
