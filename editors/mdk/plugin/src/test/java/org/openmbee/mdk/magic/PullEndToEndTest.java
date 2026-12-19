package org.openmbee.mdk.magic;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.google.gson.JsonArray;
import com.google.gson.JsonObject;
import java.nio.file.Path;
import java.time.Duration;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.openmbee.mdk.magic.engine.Engine;
import org.openmbee.mdk.magic.source.V2TextualSource;
import org.openmbee.opensysml.ConnectionOptions;
import org.openmbee.opensysml.repository.ApiConfig;
import org.openmbee.opensysml.repository.FakeSysmlApi;
import org.openmbee.opensysml.repository.Publisher;
import org.openmbee.opensysml.repository.Puller;
import org.openmbee.opensysml.repository.SysmlApiClient;

/** Drives a branch on an API server → the real service's conversion from api-json → SysML v2 text. */
class PullEndToEndTest {
  private static final String MODEL = """
      package Mission {
        part def Wheel {
          attribute radius : ScalarValues::Real = 0.25;
        }
        part def Rover {
          attribute mass : ScalarValues::Real = 899.0;
          attribute wheelCount : ScalarValues::Integer = 6;
          part wheels : Wheel[6];
        }
        requirement def MassLimit {
          subject rover : Rover;
          require constraint { rover.mass < 1000.0 }
        }
        part rover : Rover;
      }
      """;

  private static Engine engine;
  private FakeSysmlApi api;
  private SysmlApiClient client;

  @BeforeAll
  static void openEngine() {
    Path binary = ServiceBinary.required();
    engine = new Engine(() -> ConnectionOptions.builder().binaryPath(binary).build());
  }

  @AfterAll
  static void closeEngine() {
    if (engine != null) engine.close();
  }

  @BeforeEach
  void start() throws Exception {
    api = new FakeSysmlApi();
    api.project("p1", "Mission", "main");
    client = new SysmlApiClient(new ApiConfig(api.url(), "", Duration.ofSeconds(10), false));
  }

  @AfterEach
  void stop() {
    api.close();
  }

  private Publisher.Result publish(String model) {
    Publisher.Target target = new Publisher.Target("p1", "", "main", Publisher.LastSeen.NEVER, true, "");
    return engine.publish(new V2TextualSource(model), new Publisher(client), target, () -> false).orElseThrow();
  }

  private Engine.Pulled pull() {
    return engine.pull(new Puller(client), new Puller.Source("p1", ""), () -> false).orElseThrow();
  }

  @Test
  void pullsTheModelABranchHoldsAsText() {
    Publisher.Result published = publish(MODEL);
    // The server holds the API's own properties only, so the text is rebuilt from structure.
    assertTrue(api.elements("p1", "main").values().stream().noneMatch(
        element -> element.keySet().stream().anyMatch(key -> key.startsWith("sysx:"))));
    int posts = api.posted.size();

    Engine.Pulled pulled = pull();

    assertEquals(published.head(), pulled.branch().commit());
    assertEquals("main", pulled.branch().branch());
    assertEquals(api.elements("p1", "main").size(), pulled.branch().elements());
    assertEquals(0, pulled.errors().size(), pulled.diagnostics().toString());
    String text = pulled.text();
    assertTrue(text.contains("package Mission"), text);
    assertTrue(text.contains("attribute mass : ScalarValues::Real = 899.0;"), text);
    assertTrue(text.contains("attribute wheelCount : ScalarValues::Integer = 6;"), text);
    assertTrue(text.contains("part wheels : Wheel[6];"), text);
    assertTrue(text.contains("rover.mass < 1000.0"), text);
    assertEquals(posts, api.posted.size());
  }

  @Test
  void thePulledTextPublishesBackWithoutAChange() {
    publish(MODEL);

    Publisher.Result again = publish(pull().text());

    assertTrue(again.commit().isEmpty(), again.describe());
  }

  @Test
  void pullsTheBranchAsItStandsNow() {
    publish(MODEL);
    publish(MODEL.replace("part rover : Rover;", "part rover : Rover;\n  part spare : Rover;"));

    String text = pull().text();

    assertTrue(text.contains("part spare : Rover;"), text);
  }

  @Test
  void refusesABranchTheServiceCannotRead() {
    JsonObject payload = new JsonObject();
    payload.addProperty("@type", "NoSuchMetaclass");
    payload.addProperty("@id", "x");
    JsonObject identity = new JsonObject();
    identity.addProperty("@id", "x");
    JsonObject version = new JsonObject();
    version.add("identity", identity);
    version.add("payload", payload);
    JsonArray versions = new JsonArray();
    versions.add(version);
    api.commit("p1", "main", versions);
    Puller puller = new Puller(client);
    Puller.Source source = new Puller.Source("p1", "main");

    RuntimeException refused = assertThrows(RuntimeException.class, () -> engine.pull(puller, source, () -> false));

    assertFalse(refused.getMessage().isBlank());
  }

  @Test
  void aCancelledPullAsksNothing() {
    publish(MODEL);
    int requests = api.requests.size();

    assertTrue(engine.pull(new Puller(client), new Puller.Source("p1", "main"), () -> true).isEmpty());
    assertEquals(requests, api.requests.size());
  }
}
