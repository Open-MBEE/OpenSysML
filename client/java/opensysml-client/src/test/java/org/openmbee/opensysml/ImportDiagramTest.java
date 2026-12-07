package org.openmbee.opensysml;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import java.util.Optional;
import org.junit.jupiter.api.AfterAll;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.Test;

/** The draw.io import against the real service, over the conformance suite's fixture. */
class ImportDiagramTest {
  private static final String PUMP_LABEL = "label=\"«part»&#xA;pump\"";

  private static Connection connection;
  private static String plant;
  private static String export;

  @BeforeAll
  static void open() throws IOException {
    connection = Connection.open(ServiceBinary.options().build());
    Path fixtures = ServiceBinary.repositoryRoot().orElseThrow().resolve("conformance/fixtures");
    plant = Files.readString(fixtures.resolve("import_diagram.sysml"));
    export = Files.readString(fixtures.resolve("import_diagram.drawio"));
  }

  @AfterAll
  static void close() {
    if (connection != null) {
      connection.close();
    }
  }

  @Test
  void anUntouchedExportChangesNothing() {
    Model model = connection.parse(plant);
    DiagramImportResult result = model.importDiagram(export);
    assertEquals("PlantViews::loopView", result.view());
    assertEquals(List.of(), result.edits());
    assertEquals("", result.content());
    assertEquals(Optional.of(model.hash()), result.modelHash());
  }

  @Test
  void aRetypedLabelRenamesTheElementAndADryRunMakesNoModel() {
    Model model = connection.parse(plant);
    assertTrue(export.contains(PUMP_LABEL), export);
    String renamed = export.replace(PUMP_LABEL, "label=\"«part»&#xA;feedPump\"");

    DiagramImportResult dry =
        model.importDiagram(
            renamed,
            DiagramImportOptions.defaults().withView("PlantViews::loopView").withDryRun(true));
    assertEquals(1, dry.edits().size(), dry.edits().toString());
    DiagramEdit edit = dry.edits().get(0);
    assertEquals("Rename", edit.kind());
    assertEquals("Plant::Loop::pump", edit.target());
    assertEquals(Optional.of("feedPump"), edit.newName());
    assertFalse(edit.cell().isEmpty());
    assertEquals(Optional.empty(), dry.modelHash());
    assertTrue(dry.content().contains("part feedPump : Pump;"), dry.content());

    DiagramImportResult made = model.importDiagram(renamed);
    assertEquals(dry.content(), made.content());
    assertEquals(1, made.documents().size());
    assertTrue(made.modelHash().isPresent());
    assertNotEquals(Optional.of(model.hash()), made.modelHash());
  }

  @Test
  void aRefusedRenameIsANotice() {
    Model model = connection.parse(plant);
    DiagramImportResult result =
        model.importDiagram(
            export.replace(PUMP_LABEL, "label=\"«part»&#xA;tank\""),
            DiagramImportOptions.defaults().withInline(true));
    assertEquals(List.of(), result.edits());
    assertEquals(1, result.notices().size(), result.notices().toString());
    assertTrue(result.notices().get(0).contains("not renamed to \"tank\""), result.notices().get(0));
  }

  @Test
  void aPageTheFileLacksAndAnEmptyFileAreRefused() {
    Model model = connection.parse(plant);
    ServiceException other =
        assertThrows(
            ServiceException.class,
            () ->
                model.importDiagram(
                    export, DiagramImportOptions.defaults().withView("PlantViews::other")));
    assertEquals(StatusCode.INVALID_ARGUMENT, other.status());
    assertTrue(other.getMessage().contains("PlantViews::other"), other.getMessage());
    ServiceException empty = assertThrows(ServiceException.class, () -> model.importDiagram(""));
    assertEquals(StatusCode.INVALID_ARGUMENT, empty.status());
  }

  @Test
  void aDrawnShapeIsDeclaredOnlyWithStructure() {
    Model model = connection.parse(plant);
    assertTrue(connection.capabilities().has(Capabilities.IMPORT_DIAGRAM_STRUCTURE));
    assertTrue(export.contains("<object id=\"n0\" label=\"«part def»&#xA;Loop\""), export);
    String drawn =
        export.replace(
            "</root>",
            "<mxCell id=\"u1\" value=\"«part» valve\" style=\"rounded=1;html=1;\" vertex=\"1\""
                + " parent=\"n0\"><mxGeometry x=\"300\" y=\"90\" width=\"80\" height=\"40\""
                + " as=\"geometry\"/></mxCell></root>");

    DiagramImportResult plain = model.importDiagram(drawn);
    assertEquals(List.of(), plain.edits());
    assertEquals(List.of("u1"), plain.unknown());

    DiagramImportResult made =
        model.importDiagram(drawn, DiagramImportOptions.defaults().withStructure(true));
    DiagramEdit edit = made.edits().get(0);
    assertEquals("add", edit.kind());
    assertEquals("add part valve to Plant::Loop", edit.target());
    assertEquals("u1", edit.cell());
    assertEquals(List.of(), made.unknown());
    assertTrue(made.content().contains("part valve;"), made.content());
    assertNotEquals(Optional.of(model.hash()), made.modelHash());
  }

  @Test
  void structureIsRefusedBeforeAskingAServiceThatWouldImportTheLayoutAlone() throws Exception {
    HttpServer server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
    server.createContext(
        "/",
        exchange -> {
          exchange.getRequestBody().readAllBytes();
          if (!exchange.getRequestURI().getPath().endsWith("/GetServerInfo")) {
            throw new IllegalStateException("the client asked " + exchange.getRequestURI());
          }
          byte[] body =
              org.openmbee.opensysml.proto.ServerInfoResponse.newBuilder()
                  .setVersion("test")
                  .addCapabilities(Capabilities.IMPORT_DIAGRAM)
                  .build()
                  .toByteArray();
          exchange.getResponseHeaders().add("Content-Type", "application/proto");
          exchange.sendResponseHeaders(200, body.length);
          try (OutputStream output = exchange.getResponseBody()) {
            output.write(body);
          }
        });
    server.start();
    try (Connection older =
        Connection.open(
            ConnectionOptions.builder()
                .service("127.0.0.1", server.getAddress().getPort())
                .build())) {
      Model model = new Model(older, "hash", List.of(), List.of());
      assertEquals(
          Capabilities.IMPORT_DIAGRAM_STRUCTURE,
          assertThrows(
                  CapabilityException.class,
                  () ->
                      model.importDiagram(
                          export, DiagramImportOptions.defaults().withStructure(true)))
              .capability());
    } finally {
      server.stop(0);
    }
  }
}
