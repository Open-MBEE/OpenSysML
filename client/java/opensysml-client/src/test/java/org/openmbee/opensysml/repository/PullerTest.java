package org.openmbee.opensysml.repository;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.google.gson.JsonArray;
import com.google.gson.JsonObject;
import com.google.gson.JsonParser;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

/** A pull against an in-process API server: what it reads, what it refuses, and that it writes nothing. */
class PullerTest {
  private FakeSysmlApi api;
  private Puller puller;

  @BeforeEach
  void start() throws Exception {
    api = new FakeSysmlApi();
    api.project("p1", "Mission", "main");
    puller = new Puller(client(""));
  }

  @AfterEach
  void stop() {
    api.close();
  }

  private SysmlApiClient client(String token) {
    return new SysmlApiClient(new ApiConfig(api.url(), token, Duration.ofSeconds(10), false));
  }

  private static JsonArray versions(int count) {
    JsonArray versions = new JsonArray();
    for (int i = 0; i < count; i++) {
      JsonObject payload = new JsonObject();
      payload.addProperty("@type", "PartDefinition");
      payload.addProperty("@id", "e" + i);
      payload.addProperty("declaredName", "E" + i);
      JsonObject identity = new JsonObject();
      identity.addProperty("@id", "e" + i);
      JsonObject version = new JsonObject();
      version.add("identity", identity);
      version.add("payload", payload);
      versions.add(version);
    }
    return versions;
  }

  private static List<String> ids(String apiJson) {
    List<String> ids = new ArrayList<>();
    JsonParser.parseString(apiJson).getAsJsonArray()
        .forEach(element -> ids.add(element.getAsJsonObject().get("@id").getAsString()));
    return ids;
  }

  @Test
  void readsTheDefaultBranchAtItsHead() {
    String head = api.commit("p1", "main", versions(3));

    Puller.Result result = puller.pull(new Puller.Source("p1", ""));

    assertEquals("p1", result.project());
    assertEquals("Mission", result.projectName());
    assertEquals("main", result.branch());
    assertEquals(head, result.commit());
    assertEquals(3, result.elements());
    assertEquals(List.of("e0", "e1", "e2"), ids(result.apiJson()));
    assertEquals("3 element(s) of branch main of project Mission (p1) at commit " + head, result.describe());
    assertFalse(api.requests.stream().anyMatch(request -> !request.startsWith("GET")), api.requests.toString());
  }

  @Test
  void readsEveryPageOfTheCommit() {
    api.commit("p1", "main", versions(7));
    api.paging = FakeSysmlApi.Paging.LINKED;
    api.pageLimit = 3;

    Puller.Result result = puller.pull(new Puller.Source("p1", "main"));

    assertEquals(7, result.elements());
    assertEquals(List.of("e0", "e1", "e2", "e3", "e4", "e5", "e6"), ids(result.apiJson()));
  }

  @Test
  void sendsTheBearerToken() {
    api.requiredToken = "secret";
    api.commit("p1", "main", versions(1));

    Puller.Source source = new Puller.Source("p1", "main");

    assertThrows(ApiException.class, () -> puller.pull(source));
    assertEquals(1, new Puller(client("secret")).pull(source).elements());
  }

  @Test
  void refusesABranchWithNoCommit() {
    Puller.Source source = new Puller.Source("p1", "main");

    ApiException refused = assertThrows(ApiException.class, () -> puller.pull(source));

    assertTrue(refused.getMessage().contains("has no commit"), refused.getMessage());
  }

  @Test
  void refusesACommitWithNoElement() {
    api.commit("p1", "main", new JsonArray());
    Puller.Source source = new Puller.Source("p1", "main");

    ApiException refused = assertThrows(ApiException.class, () -> puller.pull(source));

    assertTrue(refused.getMessage().contains("holds no element"), refused.getMessage());
  }

  @Test
  void refusesAnElementWithoutAType() {
    JsonArray versions = versions(1);
    versions.get(0).getAsJsonObject().getAsJsonObject("payload").remove("@type");
    api.commit("p1", "main", versions);
    Puller.Source source = new Puller.Source("p1", "main");

    ApiException refused = assertThrows(ApiException.class, () -> puller.pull(source));

    assertTrue(refused.getMessage().contains("without an @id or an @type"), refused.getMessage());
  }

  @Test
  void refusesAnUnknownProjectOrBranch() {
    Puller.Source noProject = new Puller.Source("nowhere", "main");
    Puller.Source noBranch = new Puller.Source("p1", "absent");

    assertThrows(ApiException.class, () -> puller.pull(noProject));
    assertThrows(ApiException.class, () -> puller.pull(noBranch));
    assertThrows(IllegalArgumentException.class, () -> new Puller.Source(" ", "main"));
  }

  @Test
  void aCancelledPullAsksNothing() {
    api.commit("p1", "main", versions(1));

    assertTrue(puller.pull(new Puller.Source("p1", "main"), () -> true).isEmpty());
    assertEquals(0, api.requests.size());
  }
}
