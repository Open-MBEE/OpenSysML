package org.openmbee.opensysml.repository;

import com.google.gson.JsonArray;
import com.google.gson.JsonObject;
import java.util.List;
import java.util.Objects;
import java.util.Optional;
import java.util.function.BooleanSupplier;

/**
 * Reads the model one project branch of a SysML v2 API server holds, as the API's JSON element
 * array: what a conversion from {@code api-json} takes. Nothing on the server is written.
 */
public final class Puller {
  private final SysmlApiClient client;

  public Puller(SysmlApiClient client) {
    this.client = Objects.requireNonNull(client);
  }

  /**
   * The branch a model is read from.
   *
   * @param project the project's id
   * @param branch the branch's id; empty is the project's default branch
   */
  public record Source(String project, String branch) {
    public Source {
      Objects.requireNonNull(project);
      Objects.requireNonNull(branch);
      if (project.isBlank()) throw new IllegalArgumentException("a pull names the id of the project to read");
    }
  }

  /**
   * What a branch held.
   *
   * @param project the project's id
   * @param projectName the project's name, empty when the server states none
   * @param branch the branch read
   * @param commit the commit the branch was at, which the elements are those of
   * @param elements how many elements the commit holds
   * @param apiJson the elements, as one JSON array
   */
  public record Result(String project, String projectName, String branch, String commit, int elements, String apiJson) {
    public String describe() {
      return elements + " element(s) of branch " + branch + " of project "
          + (projectName.isEmpty() ? project : projectName + " (" + project + ")") + " at commit " + commit;
    }
  }

  /** Reads the branch {@code source} names. */
  public Result pull(Source source) {
    return pull(source, () -> false).orElseThrow();
  }

  /**
   * Reads as {@link #pull(Source)} does, unless {@code cancelled} answers true on the way: the
   * result is then empty. A branch with no commit, or a commit with no element, is refused, since
   * there is no model in it to read.
   */
  public Optional<Result> pull(Source source, BooleanSupplier cancelled) {
    Objects.requireNonNull(source);
    Objects.requireNonNull(cancelled);
    if (cancelled.getAsBoolean()) return Optional.empty();
    SysmlApiClient.ProjectInfo project = Publisher.existingProject(client, source.project());
    String branchId = source.branch().isBlank() ? project.defaultBranch() : source.branch().strip();
    if (branchId.isEmpty()) {
      throw new ApiException("project " + project.id() + " names no default branch; name the branch to pull");
    }
    if (cancelled.getAsBoolean()) return Optional.empty();
    String head = client.branch(project.id(), branchId).head();
    if (head.isEmpty()) {
      throw new ApiException("branch " + branchId + " of " + project.id() + " has no commit, so there is no model to pull");
    }
    if (cancelled.getAsBoolean()) return Optional.empty();
    List<JsonObject> held = client.elements(project.id(), head);
    if (cancelled.getAsBoolean()) return Optional.empty();
    JsonArray elements = new JsonArray();
    for (JsonObject element : held) {
      if (SysmlApiClient.text(element, "@id").isEmpty() || SysmlApiClient.text(element, "@type").isEmpty()) {
        throw new ApiException("commit " + head + " of " + project.id() + " holds an element without an @id or an @type");
      }
      elements.add(element);
    }
    if (elements.isEmpty()) {
      throw new ApiException("commit " + head + " of branch " + branchId + " of " + project.id() + " holds no element to pull");
    }
    return Optional.of(new Result(project.id(), project.name(), branchId, head, elements.size(), elements.toString()));
  }
}
