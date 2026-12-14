package org.openmbee.opensysml;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;
import org.openmbee.opensysml.proto.GetSymbolRequest;
import org.openmbee.opensysml.proto.MemberInfo;
import org.openmbee.opensysml.proto.ServerInfoResponse;
import org.openmbee.opensysml.proto.SymbolInfo;
import org.openmbee.opensysml.proto.SymbolResponse;

/** A feature's direction relative to the type it is read as a member of. */
class MemberDirectionTest {

  private static final String PORTS =
      """
      package P {
        port def CmdPort {
          out attribute cmd;
          in attribute ack;
        }
        part def Device {
          port pOut : CmdPort;
          port pIn : ~CmdPort;
        }
      }
      """;

  private static final String PORT = "P::Device::pIn";
  private static final String OWNED = "P::Device::pIn::own";
  private static final String CMD = "P::CmdPort::cmd";

  /** The direction each of the port definition's two features states, by name. */
  private static Map<String, String> directions(List<Symbol> symbols) {
    Map<String, String> directions = new LinkedHashMap<>();
    for (Symbol symbol : symbols) {
      if (symbol.name().equals("cmd") || symbol.name().equals("ack")) {
        directions.put(symbol.name(), symbol.metadata().getOrDefault("direction", ""));
      }
    }
    return directions;
  }

  @Test
  void aConjugatedPortsMembersStateTheirDirectionRelativeToThePort() {
    try (Connection connection = Connection.open(ServiceBinary.options().build())) {
      assertTrue(connection.capabilities().has(Capabilities.SYMBOL_MEMBER_DIRECTION));
      Model model = connection.parse(PORTS);
      assertEquals(
          Map.of("cmd", "in", "ack", "out"), directions(model.members(model.symbol(PORT))));
      assertEquals(
          Map.of("cmd", "out", "ack", "in"),
          directions(model.members(model.symbol("P::Device::pOut"))));
      // The declaring definition's own listing keeps the directions as written.
      assertEquals(
          Map.of("cmd", "out", "ack", "in"),
          directions(model.members(model.symbol("P::CmdPort"))));
      // A document root lists no members of its own: its declarations are its children.
      Symbol root = model.root().orElseThrow();
      assertTrue(root.members().isEmpty());
      assertEquals(List.of("P"), model.members(root).stream().map(Symbol::name).toList());
    }
  }

  @Test
  void aLookupNamingTheTypeItReadsAMemberOfReportsTheRelativeDirection() {
    try (Connection connection = Connection.open(ServiceBinary.options().build())) {
      Model model = connection.parse(PORTS);
      SymbolOptions named = SymbolOptions.defaults().lookup(Lookup.QUALIFIED_NAME);
      assertEquals("out", model.symbol(CMD, named).metadata().get("direction"));
      assertEquals("in", model.symbol(CMD, named.asMemberOf(PORT)).metadata().get("direction"));
      assertEquals(
          "out",
          model
              .findSymbol("P::CmdPort::ack", named.asMemberOf(PORT))
              .orElseThrow()
              .metadata()
              .get("direction"));
      assertEquals(
          "out",
          model.symbol(CMD, named.asMemberOf("P::Device::pOut")).metadata().get("direction"));
    }
  }

  @Test
  void aMemberDirectionIsNotAskedOfAServiceThatDoesNotReportIt() throws Exception {
    List<GetSymbolRequest> asked = new ArrayList<>();
    HttpServer server = serverReporting(asked, Capabilities.SYMBOL_MEMBERS);
    server.start();
    try (Connection older = open(server)) {
      Model model = new Model(older, "hash", List.of(), List.of());
      SymbolOptions relative = SymbolOptions.defaults().asMemberOf(PORT);
      assertEquals(
          Capabilities.SYMBOL_MEMBER_DIRECTION,
          assertThrows(CapabilityException.class, () -> model.symbol(CMD, relative)).capability());
      assertEquals(
          Capabilities.SYMBOL_MEMBER_DIRECTION,
          assertThrows(CapabilityException.class, () -> model.findSymbol(CMD, relative))
              .capability());
      assertEquals(List.of(), asked, "a refused lookup reaches no service");

      // A listing still works there, stating the declared direction: nothing names the symbol.
      assertEquals(2, model.members(model.symbol(PORT)).size());
      assertEquals(List.of("", "", ""), asked.stream().map(GetSymbolRequest::getMemberOf).toList());
    } finally {
      server.stop(0);
    }
  }

  @Test
  void aListingNamesTheListingSymbolToAServiceThatReportsMemberDirections() throws Exception {
    List<GetSymbolRequest> asked = new ArrayList<>();
    HttpServer server =
        serverReporting(asked, Capabilities.SYMBOL_MEMBERS, Capabilities.SYMBOL_MEMBER_DIRECTION);
    server.start();
    try (Connection current = open(server)) {
      Model model = new Model(current, "hash", List.of(), List.of());
      model.members(model.symbol(PORT));
      model.symbol(CMD, SymbolOptions.defaults().asMemberOf("P::Device::pOut"));
      model.symbol(CMD, SymbolOptions.defaults().asMemberOf(""));
      assertEquals(
          List.of(
              Map.entry(PORT, ""),
              Map.entry(OWNED, PORT),
              Map.entry(CMD, PORT),
              Map.entry(CMD, "P::Device::pOut"),
              Map.entry(CMD, "")),
          asked.stream()
              .map(request -> Map.entry(request.getSymbolId(), request.getMemberOf()))
              .toList());
    } finally {
      server.stop(0);
    }
  }

  @Test
  void aListingWalksTheOwnedMembersOfAServiceThatListsNoOthers() throws Exception {
    List<GetSymbolRequest> asked = new ArrayList<>();
    HttpServer server = serverReporting(asked, Capabilities.SYMBOL_MEMBER_DIRECTION);
    server.start();
    try (Connection unlisted = open(server)) {
      Model model = new Model(unlisted, "hash", List.of(), List.of());
      model.members(model.symbol(PORT));
      assertEquals(
          List.of(Map.entry(OWNED, PORT)),
          asked.stream()
              .skip(1)
              .map(request -> Map.entry(request.getSymbolId(), request.getMemberOf()))
              .toList());
    } finally {
      server.stop(0);
    }
  }

  @Test
  void theOptionsKeepTheTypeAcrossTheirOtherChoices() {
    SymbolOptions relative = SymbolOptions.defaults().asMemberOf(PORT);
    assertEquals("", SymbolOptions.defaults().memberOf());
    assertEquals("", new SymbolOptions(true, false, Lookup.EITHER, List.of(), false, false).memberOf());
    assertEquals(
        PORT,
        relative
            .withLibraryMembers(true)
            .byReportedId(true)
            .lookup(Lookup.ELEMENT_ID)
            .withProperties(List.of("owner"))
            .withImplied(true)
            .withAllSupertypes(true)
            .memberOf());
    assertThrows(NullPointerException.class, () -> relative.asMemberOf(null));
  }

  private static Connection open(HttpServer server) {
    return Connection.open(
        ConnectionOptions.builder().service("127.0.0.1", server.getAddress().getPort()).build());
  }

  /**
   * A service reporting {@code capabilities} and answering {@code GetSymbol} with a port that owns
   * one member and inherits another, recording each request in {@code asked}.
   */
  private static HttpServer serverReporting(List<GetSymbolRequest> asked, String... capabilities)
      throws IOException {
    HttpServer server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
    server.createContext(
        "/",
        exchange -> {
          byte[] received = exchange.getRequestBody().readAllBytes();
          byte[] body;
          if (exchange.getRequestURI().getPath().endsWith("/GetServerInfo")) {
            body =
                ServerInfoResponse.newBuilder()
                    .setVersion("test")
                    .addAllCapabilities(List.of(capabilities))
                    .build()
                    .toByteArray();
          } else if (exchange.getRequestURI().getPath().endsWith("/GetSymbol")) {
            GetSymbolRequest request = GetSymbolRequest.parseFrom(received);
            asked.add(request);
            body = SymbolResponse.newBuilder().setSymbol(answer(request)).build().toByteArray();
          } else {
            throw new IllegalStateException("the client asked " + exchange.getRequestURI());
          }
          exchange.getResponseHeaders().add("Content-Type", "application/proto");
          exchange.sendResponseHeaders(200, body.length);
          try (OutputStream output = exchange.getResponseBody()) {
            output.write(body);
          }
        });
    return server;
  }

  private static SymbolInfo answer(GetSymbolRequest request) {
    SymbolInfo.Builder symbol = SymbolInfo.newBuilder().setId(request.getSymbolId());
    if (!request.getSymbolId().equals(PORT)) {
      return symbol.setName("cmd").setKind("attributeUsage").build();
    }
    return symbol
        .setName("pIn")
        .setKind("portUsage")
        .addChildIds(OWNED)
        .addMembers(MemberInfo.newBuilder().setId(OWNED).setName("own").setKind("attributeUsage"))
        .addMembers(
            MemberInfo.newBuilder()
                .setId(CMD)
                .setName("cmd")
                .setKind("attributeUsage")
                .setInherited(true)
                .setInheritedFrom("P::CmdPort"))
        .build();
  }
}
