package org.openmbee.mdk.magic.actions;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.junit.jupiter.api.Assumptions.assumeTrue;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFileAttributeView;
import java.nio.file.attribute.PosixFilePermission;
import java.nio.file.attribute.PosixFilePermissions;
import java.util.List;
import java.util.Set;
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
  void aReplacedFileKeepsItsPermissions(@TempDir Path directory) throws IOException {
    assumeTrue(Files.getFileAttributeView(directory, PosixFileAttributeView.class) != null);
    Path destination = directory.resolve("model.sysml");
    Files.writeString(destination, "package Old;\n");
    Set<PosixFilePermission> shared = PosixFilePermissions.fromString("rw-rw-r--");
    Files.setPosixFilePermissions(destination, shared);
    PullAction.write(destination, "package New;\n");
    assertEquals(shared, Files.getPosixFilePermissions(destination));
    assertEquals("package New;\n", Files.readString(destination));
  }

  @Test
  void aWriteThatTakesOnlyPartIsContinued() throws IOException {
    java.io.ByteArrayOutputStream taken = new java.io.ByteArrayOutputStream();
    java.nio.channels.WritableByteChannel oneByteAtATime =
        new java.nio.channels.WritableByteChannel() {
          @Override
          public int write(java.nio.ByteBuffer source) {
            taken.write(source.get());
            return 1;
          }

          @Override
          public boolean isOpen() {
            return true;
          }

          @Override
          public void close() {
            // The channel holds nothing to release.
          }
        };
    PullAction.writeFully(
        oneByteAtATime, java.nio.charset.StandardCharsets.UTF_8.encode("package Motor;\n"));
    assertEquals("package Motor;\n", taken.toString(java.nio.charset.StandardCharsets.UTF_8));
  }

  @Test
  void aReadOnlyFileIsReplacedAndStaysReadOnly(@TempDir Path directory) throws IOException {
    assumeTrue(Files.getFileAttributeView(directory, PosixFileAttributeView.class) != null);
    Path destination = directory.resolve("model.sysml");
    Files.writeString(destination, "package Old;\n");
    Set<PosixFilePermission> readOnly = PosixFilePermissions.fromString("r--r-----");
    Files.setPosixFilePermissions(destination, readOnly);
    PullAction.write(destination, "package New;\n");
    assertEquals(readOnly, Files.getPosixFilePermissions(destination));
    assertEquals("package New;\n", Files.readString(destination));
  }

  @Test
  void aNewFileIsNotOwnerOnlyUnlessTheUserMakesFilesSo(@TempDir Path directory) throws IOException {
    assumeTrue(Files.getFileAttributeView(directory, PosixFileAttributeView.class) != null);
    Path plain = Files.writeString(directory.resolve("plain.sysml"), "");
    Path destination = directory.resolve("model.sysml");
    PullAction.write(destination, "package New;\n");
    assertEquals(Files.getPosixFilePermissions(plain), Files.getPosixFilePermissions(destination));
  }

  @Test
  void aLinkIsWrittenThroughToItsFile(@TempDir Path directory) throws IOException {
    Path target = Files.createDirectory(directory.resolve("shared")).resolve("model.sysml");
    Files.writeString(target, "package Old;\n");
    Path link = directory.resolve("link.sysml");
    try {
      Files.createSymbolicLink(link, target);
    } catch (UnsupportedOperationException | IOException unavailable) {
      assumeTrue(false, "no symbolic links here: " + unavailable);
    }
    PullAction.write(link, "package New;\n");
    assertTrue(Files.isSymbolicLink(link));
    assertEquals("package New;\n", Files.readString(target));
    try (var listed = Files.list(target.getParent())) {
      assertEquals(List.of(target), listed.toList());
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
