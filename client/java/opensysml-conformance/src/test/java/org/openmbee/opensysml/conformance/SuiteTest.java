package org.openmbee.opensysml.conformance;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.junit.jupiter.api.Assumptions.assumeTrue;

import org.openmbee.opensysml.Connection;
import org.openmbee.opensysml.ConnectionOptions;
import org.openmbee.opensysml.Encoding;
import java.io.ByteArrayOutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.List;
import java.util.Optional;
import java.util.Set;
import java.util.function.UnaryOperator;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

/**
 * Runs the shared suite through the client, over both Connect encodings, and shows the comparison
 * is not vacuous: with an answer deliberately corrupted the same scenarios fail.
 */
class SuiteTest {

  private static Path conformance;
  private static List<Scenario> scenarios;

  @BeforeAll
  static void readTheSuite() {
    conformance = Main.conformanceDirectory();
    scenarios = Scenarios.load(conformance.resolve("scenarios"));
    assertTrue(Files.isDirectory(conformance.resolve("fixtures")));
  }

  @Test
  void everyCoveredScenarioPassesOverProtobufBodies() {
    Report.Summary summary = run(Encoding.PROTOBUF, Mutations.NONE);
    assertEquals(0, summary.failed, () -> failures(summary));
    assertEquals(0, summary.errored, () -> failures(summary));
    assertEquals(scenarios.size(), summary.passed + summary.skipped);
    assertTrue(summary.passed > 20, "only " + summary.passed + " scenarios ran");
  }

  @Test
  void theSameScenariosPassOverJsonBodies() {
    Report.Summary protobuf = run(Encoding.PROTOBUF, Mutations.NONE);
    Report.Summary json = run(Encoding.JSON, Mutations.NONE);
    assertEquals(protobuf.passed, json.passed);
    assertEquals(0, json.failed, () -> failures(json));
    assertEquals(0, json.errored, () -> failures(json));
  }

  @Test
  void coveredScenariosPassInProcess() {
    String wasm = System.getenv(ConnectionOptions.WASM_ENV);
    assumeTrue(wasm != null && !wasm.isBlank(), "set " + ConnectionOptions.WASM_ENV);
    var options = ConnectionOptions.builder().inProcess(Path.of(wasm))
        .requestTimeout(Duration.ofMinutes(5)).build();
    // sysml-wasm exposes this subset of the service RPCs.
    var methods = Set.of("ParseFile", "ParseSources", "GetServerInfo", "GetDiagnostics",
        "GetSymbol", "Evaluate", "Instantiate", "ExecuteAction", "ExecuteState", "RenderView",
        "RenderDocument");
    var serviceOnly = Set.of(
        // The module advertises a smaller capability set than sysml-grpc.
        "server_info/reports_the_capabilities_clients_negotiate_on",
        // The WASM frontend does not implement the service's lint controls.
        "diagnostics/an_unknown_lint_code_is_refused",
        "diagnostics/disable_lint_leaves_a_lint_out",
        "diagnostics/enable_lint_keeps_an_opt_in_lint_in",
        // The WASM frontend does not apply the service's draw policy or clock step.
        "execute_action/an_unknown_draw_policy_is_refused",
        "execute_action/clock_step_rounds_a_wait_up_to_the_next_tick",
        // Durable rendering element IDs require the service's converter.
        "render_view/nodes_ports_and_edges_carry_durable_element_ids");
    var supported = scenarios.stream()
        .filter(scenario -> methods.contains(scenario.method()) && !serviceOnly.contains(scenario.id()))
        .toList();
    Report.Summary summary = run(options, "wasip1", Mutations.NONE, supported);
    assertEquals(0, summary.failed, () -> failures(summary));
    assertEquals(0, summary.errored, () -> failures(summary));
    assertTrue(summary.passed > 20, "only " + summary.passed + " scenarios ran");
  }

  @Test
  void aRequestedStateTraceSurvivesTheJavaConformanceAdapter() {
    Scenario scenario =
        scenarios.stream()
            .filter(item -> item.id().equals("execute_state/a_requested_trace_reports_transitions"))
            .findFirst()
            .orElseThrow();
    ByteArrayOutputStream captured = new ByteArrayOutputStream();
    try (Connection connection =
            Connection.open(
                ConnectionOptions.builder()
                    .binaryPath(ServiceBinary.required())
                    .encoding(Encoding.PROTOBUF)
                    .build());
        PrintStream out = new PrintStream(captured, true, StandardCharsets.UTF_8)) {
      Runner runner =
          new Runner(
              "trace",
              connection,
              conformance.resolve("fixtures"),
              out,
              true,
              Mutations.NONE);
      Report.Summary summary = runner.runAll(List.of(scenario), Optional.empty());
      assertEquals(1, summary.passed, () -> captured.toString(StandardCharsets.UTF_8));
    }
  }

  @Test
  void theSkippedScenariosAreTheOnesThePublicApiDoesNotCover() {
    Report.Summary summary = run(Encoding.PROTOBUF, Mutations.NONE);
    List<Report.Result> skipped =
        summary.results.stream().filter(result -> result.outcome.equals("skip")).toList();
    for (Report.Result result : skipped) {
      assertTrue(Api.declared(result.rpc), result.rpc + " is not an RPC of the service");
      if (Api.COVERED.contains(result.rpc)) {
        assertFalse(
            result.reason.startsWith("the public API does not cover"),
            result.id + " is skipped as uncovered, yet " + result.rpc + " is covered");
      }
    }
    for (String rpc : Api.COVERED) {
      assertTrue(
          summary.results.stream()
              .anyMatch(result -> result.rpc.equals(rpc) && result.outcome.equals("pass")),
          rpc + " is covered and must run at least one scenario");
    }
    assertEquals(summary.skipped, summary.results.stream().filter(r -> r.outcome.equals("skip")).count());
  }

  @Test
  void aCorruptedAnswerIsCaught() {
    for (Mutations mutation :
        List.of(Mutations.PERTURB_REALS, Mutations.TRUNCATE_LISTS, Mutations.REWRITE_STRINGS)) {
      Report.Summary summary = run(Encoding.PROTOBUF, mutation);
      assertTrue(summary.failed > 0, mutation + " changed an answer and no scenario noticed");
      assertEquals(0, summary.errored, () -> failures(summary));
    }
  }

  @Test
  void theReportIsWrittenInTheShapeTheGoRunnerWrites(@TempDir Path directory) throws Exception {
    Report report = new Report();
    report.add(run(Encoding.PROTOBUF, Mutations.NONE));
    Path file = directory.resolve("report.json");
    Files.writeString(
        file, new com.google.gson.Gson().toJson(report) + "\n", StandardCharsets.UTF_8);
    String written = Files.readString(file, StandardCharsets.UTF_8);
    assertTrue(written.contains("\"duration_ms\""), written.substring(0, 200));
    assertTrue(written.contains("\"protocols\""));
    assertTrue(written.contains("\"skipped\""));
    assertFalse(written.contains("durationMs"));
  }

  private static Report.Summary run(Encoding encoding, UnaryOperator<com.google.protobuf.Message> mutation) {
    ConnectionOptions options =
        ConnectionOptions.builder().binaryPath(ServiceBinary.required()).encoding(encoding).build();
    return run(options, encoding == Encoding.JSON ? "connect-json" : "connect", mutation, scenarios);
  }

  private static Report.Summary run(ConnectionOptions options, String protocol,
      UnaryOperator<com.google.protobuf.Message> mutation, List<Scenario> cases) {
    ByteArrayOutputStream captured = new ByteArrayOutputStream();
    try (Connection connection = Connection.open(options);
        PrintStream out = new PrintStream(captured, true, StandardCharsets.UTF_8)) {
      Runner runner =
          new Runner(
              protocol,
              connection,
              conformance.resolve("fixtures"),
              out,
              false,
              mutation);
      return runner.runAll(cases, Optional.empty());
    }
  }

  private static String failures(Report.Summary summary) {
    StringBuilder message = new StringBuilder();
    for (Report.Result result : summary.results) {
      if (result.outcome.equals("fail") || result.outcome.equals("error")) {
        message.append(result.outcome).append(' ').append(result.id).append(": ");
        message.append(result.reason == null ? result.failures : result.reason).append('\n');
      }
    }
    return message.toString();
  }
}
