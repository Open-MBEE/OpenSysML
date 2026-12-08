package org.openmbee.opensysml;

import java.util.Objects;
import java.util.Optional;

/**
 * One edit a draw.io import makes.
 *
 * @param kind what the edit sets: {@code Layout}, {@code Route}, {@code Style}, {@code Canvas},
 *     {@code Note}, {@code Picture} or {@code Rename}; with {@link
 *     DiagramImportOptions#withStructure} also what the file authors: {@code add}, {@code connect}
 *     or {@code delete}
 * @param target the element or the connection the edit is about; {@code ""} for the page; what an
 *     authoring edit does, as {@code add part valve to Plant::Loop}
 * @param newName the name a {@code Rename} gives; empty otherwise
 * @param label the label of the cell the edit was read from
 * @param cell the id of the draw.io cell the edit was read from
 */
public record DiagramEdit(
    String kind, String target, Optional<String> newName, String label, String cell) {
  /** Validates the components. */
  public DiagramEdit {
    Objects.requireNonNull(kind, "kind");
    Objects.requireNonNull(target, "target");
    Objects.requireNonNull(newName, "newName");
    Objects.requireNonNull(label, "label");
    Objects.requireNonNull(cell, "cell");
  }
}
