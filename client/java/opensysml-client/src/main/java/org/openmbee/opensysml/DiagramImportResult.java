package org.openmbee.opensysml;

import java.util.List;
import java.util.Objects;
import java.util.Optional;
import org.openmbee.opensysml.proto.ImportDiagramResponse;

/**
 * What {@link Model#importDiagram} answers: the edits a draw.io file made and the edited model.
 *
 * @param view the qualified name of the view imported
 * @param edits the edits, in the order they are written
 * @param unmatched elements the view draws that the file's cells no longer name
 * @param unknown ids of cells that name nothing the view draws
 * @param deleted elements whose cells the file no longer holds; the model keeps them
 * @param notices what the import declined, such as a refused rename
 * @param documents every edited document
 * @param content the edited content of a one-document model; {@code ""} when nothing changed
 * @param modelHash the hash of the imported model, the given model's when nothing changed; empty
 *     on a dry run
 * @param wire the response as the service answered it
 */
public record DiagramImportResult(
    String view,
    List<DiagramEdit> edits,
    List<String> unmatched,
    List<String> unknown,
    List<String> deleted,
    List<String> notices,
    List<EditedDocument> documents,
    String content,
    Optional<String> modelHash,
    ImportDiagramResponse wire) {
  /** Validates the components and makes the lists immutable. */
  public DiagramImportResult {
    Objects.requireNonNull(view, "view");
    edits = List.copyOf(Objects.requireNonNull(edits, "edits"));
    unmatched = List.copyOf(Objects.requireNonNull(unmatched, "unmatched"));
    unknown = List.copyOf(Objects.requireNonNull(unknown, "unknown"));
    deleted = List.copyOf(Objects.requireNonNull(deleted, "deleted"));
    notices = List.copyOf(Objects.requireNonNull(notices, "notices"));
    documents = List.copyOf(Objects.requireNonNull(documents, "documents"));
    Objects.requireNonNull(content, "content");
    Objects.requireNonNull(modelHash, "modelHash");
    Objects.requireNonNull(wire, "wire");
  }
}
