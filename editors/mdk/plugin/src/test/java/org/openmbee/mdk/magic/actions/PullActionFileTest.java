package org.openmbee.mdk.magic.actions;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.List;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.openmbee.opensysml.repository.Puller;

class PullActionFileTest {
  @Test
  void replacesTheFileAndLeavesNothingBeside(@TempDir Path directory) throws IOException {
    Path destination = directory.resolve("model.sysml");
    Files.writeString(destination, "package Old;\n");
    PullAction.write(destination, "package New;\n");
    assertEquals("package New;\n", Files.readString(destination));
    try (var listed = Files.list(directory)) {
      assertEquals(List.of(destination), listed.toList());
    }
  }

  @Test
  void aWriteThatFailsLeavesTheFileItWouldReplace(@TempDir Path directory) throws IOException {
    Path destination = directory.resolve("model.sysml");
    Files.writeString(destination, "package Old;\n");
    // A lone surrogate has no UTF-8 form, so the write fails.
    assertThrows(IOException.class, () -> PullAction.write(destination, "package New;\n\uD800"));
    assertEquals("package Old;\n", Files.readString(destination));
    try (var listed = Files.list(directory)) {
      assertEquals(List.of(destination), listed.toList());
    }
  }

  @Test
  void namesTheFileAfterTheProject() {
    assertEquals("Mars_Rover.sysml", PullAction.fileName(branch("Mars / Rover")));
    assertEquals("p-1.sysml", PullAction.fileName(branch("")));
    assertEquals("pulled.sysml", PullAction.fileName(branch("../..")));
  }

  private static Puller.Result branch(String name) {
    return new Puller.Result("p-1", name, "main", "c-1", 1, "[]");
  }
}
