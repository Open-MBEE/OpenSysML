package org.openmbee.opensysml;

import java.util.Objects;
import java.util.Optional;

/**
 * How {@link Model#importDiagram(String, DiagramImportOptions)} imports a draw.io file.
 *
 * @param view the page to import, by the view's qualified name; empty for the file's only page
 * @param inline whether each annotation is written beside the element it is about rather than in
 *     the view's body
 * @param dryRun whether to report the edits and the notation they amount to without changing the
 *     model
 * @param acceptDocuments whether to accept a multi-document model's edited documents
 * @param structure whether the file authors the model as well, as {@code sysml -import-structure}
 *     does: a shape or line drawn is declared and an element whose cells were deleted is deleted
 */
public record DiagramImportOptions(
    Optional<String> view,
    boolean inline,
    boolean dryRun,
    boolean acceptDocuments,
    boolean structure) {
  /** Validates the components. */
  public DiagramImportOptions {
    Objects.requireNonNull(view, "view");
  }

  /** The service's defaults: the file's only page, written into the view's body. */
  public static DiagramImportOptions defaults() {
    return new DiagramImportOptions(Optional.empty(), false, false, false, false);
  }

  /** These options, importing the page of the view named. */
  public DiagramImportOptions withView(String name) {
    return new DiagramImportOptions(
        Optional.of(Objects.requireNonNull(name, "name")), inline, dryRun, acceptDocuments, structure);
  }

  /** These options, writing each annotation beside the element it is about. */
  public DiagramImportOptions withInline(boolean value) {
    return new DiagramImportOptions(view, value, dryRun, acceptDocuments, structure);
  }

  /** These options, reporting the edits without changing the model. */
  public DiagramImportOptions withDryRun(boolean value) {
    return new DiagramImportOptions(view, inline, value, acceptDocuments, structure);
  }

  /** These options, accepting a multi-document model's edited documents. */
  public DiagramImportOptions withAcceptDocuments(boolean value) {
    return new DiagramImportOptions(view, inline, dryRun, value, structure);
  }

  /**
   * These options, letting the file author the model: its drawn shapes and lines declared and the
   * elements of its deleted cells deleted. Needs {@link Capabilities#IMPORT_DIAGRAM_STRUCTURE}.
   */
  public DiagramImportOptions withStructure(boolean value) {
    return new DiagramImportOptions(view, inline, dryRun, acceptDocuments, value);
  }
}
