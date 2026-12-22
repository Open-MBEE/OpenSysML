package org.openmbee.opensysml;

import java.util.List;
import java.util.Objects;

/**
 * The notation and optional serialized form of a rendered view.
 *
 * @param ports how much of each port to draw
 * @param show optional notation elements to display
 * @param depth levels of nested elements to draw, zero for the view's default
 * @param compartments which owned members to fold into rows
 * @param roles whether to share equivalent actor and subject nodes across cases
 * @param form serialized form, such as {@code "dot"} or {@code "mermaid"}; empty for data only
 * @param palette the named graph color palette
 * @param style the named drawing style
 * @param lines the edge routing style
 * @param direction the graph flow direction
 * @param link the source link template
 * @param unplaced the placement of nodes without a position
 */
public record RenderViewOptions(
    RenderViewPorts ports,
    List<String> show,
    int depth,
    String compartments,
    RenderViewRoles roles,
    String form,
    String palette,
    String style,
    String lines,
    String direction,
    String link,
    String unplaced) {

  /** Copies the notation selections and validates the depth. */
  public RenderViewOptions {
    Objects.requireNonNull(ports, "ports");
    show = List.copyOf(show);
    if (depth < 0) {
      throw new IllegalArgumentException("depth must be a non-negative integer");
    }
    Objects.requireNonNull(compartments, "compartments");
    Objects.requireNonNull(roles, "roles");
    Objects.requireNonNull(form, "form");
    Objects.requireNonNull(palette, "palette");
    Objects.requireNonNull(style, "style");
    Objects.requireNonNull(lines, "lines");
    Objects.requireNonNull(direction, "direction");
    Objects.requireNonNull(link, "link");
    Objects.requireNonNull(unplaced, "unplaced");
  }

  /**
   * Uses the service defaults, and requests only the serialized form in addition to the data.
   *
   * @param form the serialized form, empty for data only
   */
  public RenderViewOptions(String form) {
    this(
        RenderViewPorts.MINIMAL, List.of(), 0, "", RenderViewRoles.SEPARATE, form,
        "", "", "", "", "", "");
  }

  boolean written() {
    return !form.isEmpty()
        || !palette.isEmpty()
        || !style.isEmpty()
        || !lines.isEmpty()
        || !direction.isEmpty()
        || !link.isEmpty()
        || !unplaced.isEmpty();
  }
}
