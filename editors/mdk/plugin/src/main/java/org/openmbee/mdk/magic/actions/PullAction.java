package org.openmbee.mdk.magic.actions;

import com.nomagic.magicdraw.actions.MDAction;
import com.nomagic.magicdraw.core.Application;
import com.nomagic.magicdraw.core.Project;
import com.nomagic.task.ProgressStatus;
import com.nomagic.ui.ProgressStatusRunner;
import java.awt.GridBagLayout;
import java.awt.event.ActionEvent;
import java.io.File;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.CharBuffer;
import java.nio.channels.SeekableByteChannel;
import java.nio.channels.WritableByteChannel;
import java.nio.charset.StandardCharsets;
import java.nio.file.AtomicMoveNotSupportedException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.nio.file.StandardOpenOption;
import java.nio.file.attribute.FileAttribute;
import java.nio.file.attribute.PosixFileAttributeView;
import java.nio.file.attribute.PosixFilePermission;
import java.nio.file.attribute.PosixFilePermissions;
import java.util.Arrays;
import java.util.List;
import java.util.Locale;
import java.util.Optional;
import java.util.Set;
import java.util.UUID;
import java.util.function.Consumer;
import java.util.function.Supplier;
import javax.swing.JFileChooser;
import javax.swing.JLabel;
import javax.swing.JOptionPane;
import javax.swing.JPanel;
import javax.swing.JPasswordField;
import javax.swing.JTextField;
import javax.swing.filechooser.FileNameExtensionFilter;
import org.openmbee.mdk.magic.engine.Engine;
import org.openmbee.mdk.magic.repository.PublishSettings;
import org.openmbee.mdk.magic.selection.Selection;
import org.openmbee.mdk.magic.ui.ResultsWindow;
import org.openmbee.opensysml.Diagnostic;
import org.openmbee.opensysml.repository.ApiConfig;
import org.openmbee.opensysml.repository.Puller;
import org.openmbee.opensysml.repository.SysmlApiClient;

/**
 * Pulls the model a project branch of a SysML v2 API server holds, as SysML v2 text: a v2 project
 * can take it in through the tool's textual import, and any project can save it as a file. The
 * server is read, never written.
 */
final class PullAction extends MDAction {
  static final String TITLE = "Magic MDK: Pull from SysML v2 API";
  private static final String SYSML_EXTENSION = ".sysml";

  private final Supplier<Engine> engine;
  private final Project project;
  private final Selection selection;

  PullAction(String categoryId, Supplier<Engine> engine, Project project, Selection selection) {
    super(categoryId + ".pull", "Pull from SysML v2 API...", null, null);
    this.engine = engine;
    this.project = project;
    this.selection = selection;
  }

  /** What the dialog collected: the server and the branch on it to read. */
  private record Request(ApiConfig config, String project, String branch) {}

  /** Runs on the EDT: asks what to pull, then hands the read to the progress runner. */
  @Override
  public void actionPerformed(ActionEvent event) {
    PublishSettings settings = PublishSettings.forModel(modelKey());
    Optional<Request> asked = ask(settings);
    if (asked.isEmpty()) return;
    Request request = asked.get();
    SysmlApiClient client;
    try {
      client = new SysmlApiClient(request.config());
    } catch (RuntimeException exception) {
      JOptionPane.showMessageDialog(
          Application.getInstance().getMainFrame(), PublishAction.message(exception), TITLE, JOptionPane.ERROR_MESSAGE);
      return;
    }
    ProgressStatusRunner.runWithProgressStatus(status -> pull(client, request, settings, status), TITLE, true, 0);
  }

  private String modelKey() {
    String file = project.getFileName();
    return file == null || file.isBlank() ? String.valueOf(project.getName()) : file;
  }

  /** The pull dialog; empty when the user backs out. */
  private Optional<Request> ask(PublishSettings settings) {
    ApiConfig environment = ApiConfig.fromEnvironment(System.getenv());
    JTextField url = new JTextField(settings.url().isEmpty() ? environment.baseUrl() : settings.url(), 36);
    JPasswordField token = new JPasswordField(36);
    JTextField projectId = new JTextField(settings.project(), 36);
    JTextField branch = new JTextField(settings.branch(), 36);

    JPanel panel = new JPanel(new GridBagLayout());
    int row = 0;
    row = PublishAction.add(panel, row, "Server URL:", url);
    row = PublishAction.add(panel, row, "Bearer token:", token);
    row = PublishAction.add(panel, row, "", new JLabel(environment.hasToken()
        ? "Empty uses the token in " + ApiConfig.ENV_TOKEN + "."
        : "Empty sends no token. It is not stored."));
    row = PublishAction.add(panel, row, "Project id:", projectId);
    row = PublishAction.add(panel, row, "Branch id:", branch);
    PublishAction.add(panel, row, "", new JLabel("Empty is the project's default branch."));

    while (true) {
      int answer = JOptionPane.showConfirmDialog(
          Application.getInstance().getMainFrame(), panel, TITLE, JOptionPane.OK_CANCEL_OPTION, JOptionPane.PLAIN_MESSAGE);
      if (answer != JOptionPane.OK_OPTION) return Optional.empty();
      char[] typed = token.getPassword();
      String bearer = typed.length == 0 ? environment.token() : new String(typed).strip();
      Arrays.fill(typed, '\0');
      String problem = null;
      ApiConfig config = environment.withBaseUrl(url.getText()).withToken(bearer);
      try {
        config.checkedBase();
      } catch (RuntimeException refused) {
        problem = PublishAction.message(refused);
      }
      if (problem == null && projectId.getText().isBlank()) problem = "Name the project to pull.";
      if (problem == null) {
        return Optional.of(new Request(config, projectId.getText().strip(), branch.getText().strip()));
      }
      JOptionPane.showMessageDialog(Application.getInstance().getMainFrame(), problem, TITLE, JOptionPane.ERROR_MESSAGE);
    }
  }

  /** Runs off the EDT under the progress dialog; what is done with the model is asked back on it. */
  private void pull(SysmlApiClient client, Request request, PublishSettings settings, ProgressStatus status) {
    String url = request.config().baseUrl();
    status.setDescription("Pulling project " + request.project() + " from " + url);
    Optional<Engine.Pulled> result;
    try {
      result = engine.get().pull(new Puller(client), new Puller.Source(request.project(), request.branch()), status::isCancel);
    } catch (RuntimeException failure) {
      String text = PublishAction.message(failure);
      ResultsWindow.onEdt(() -> JOptionPane.showMessageDialog(
          Application.getInstance().getMainFrame(), "Pull failed: " + text, TITLE, JOptionPane.ERROR_MESSAGE));
      return;
    }
    if (result.isEmpty()) return;
    Engine.Pulled pulled = result.get();
    settings.remember(url, pulled.branch().project(), pulled.branch().branch());
    ResultsWindow.onEdt(() -> {
      if (deliver(pulled)) {
        // The project now holds the branch as of this commit, which a later publication is held to.
        settings.sawHead(url, pulled.branch().project(), pulled.branch().branch(), pulled.branch().commit());
      }
    });
  }

  /** On the EDT: imports the pulled model or saves it, as the user chooses; whether it went into the project. */
  private boolean deliver(Engine.Pulled pulled) {
    List<Diagnostic> errors = pulled.errors();
    String summary = "Pulled " + pulled.branch().describe() + ".";
    Optional<Consumer<String>> importer = errors.isEmpty() ? selection.importText() : Optional.empty();
    if (importer.isEmpty()) {
      String why = errors.isEmpty()
          ? "This project is not a SysML v2 project, so the model cannot be imported into it."
          : "The model reads back with " + errors.size() + " error(s), so it is not imported; the first: "
              + errors.get(0).message();
      int answer = JOptionPane.showConfirmDialog(
          Application.getInstance().getMainFrame(), summary + "\n" + why + "\n\nSave it as a SysML v2 file?", TITLE,
          JOptionPane.OK_CANCEL_OPTION, errors.isEmpty() ? JOptionPane.QUESTION_MESSAGE : JOptionPane.WARNING_MESSAGE);
      if (answer == JOptionPane.OK_OPTION) save(pulled);
      return false;
    }
    String[] choices = {"Import into " + project.getName(), "Save as file...", "Cancel"};
    int answer = JOptionPane.showOptionDialog(
        Application.getInstance().getMainFrame(),
        summary + "\n\nImport it into this project, or save it as a SysML v2 file?", TITLE,
        JOptionPane.DEFAULT_OPTION, JOptionPane.QUESTION_MESSAGE, null, choices, choices[0]);
    if (answer == 1) save(pulled);
    if (answer != 0) return false;
    try {
      importer.get().accept(pulled.text());
    } catch (RuntimeException failure) {
      JOptionPane.showMessageDialog(
          Application.getInstance().getMainFrame(), "Import failed: " + PublishAction.message(failure), TITLE,
          JOptionPane.ERROR_MESSAGE);
      return false;
    }
    JOptionPane.showMessageDialog(
        Application.getInstance().getMainFrame(), "Imported " + pulled.branch().describe() + " into " + project.getName() + ".",
        TITLE, JOptionPane.INFORMATION_MESSAGE);
    return true;
  }

  private void save(Engine.Pulled pulled) {
    Optional<Path> chosen = chooseDestination(pulled.branch());
    if (chosen.isEmpty()) return;
    try {
      write(chosen.get(), pulled.text());
    } catch (IOException | RuntimeException failure) {
      JOptionPane.showMessageDialog(
          Application.getInstance().getMainFrame(), "Could not write " + chosen.get() + ": " + failure.getMessage(), TITLE,
          JOptionPane.ERROR_MESSAGE);
      return;
    }
    JOptionPane.showMessageDialog(
        Application.getInstance().getMainFrame(), "Wrote " + pulled.branch().describe() + " to " + chosen.get() + ".",
        TITLE, JOptionPane.INFORMATION_MESSAGE);
  }

  /** Writes every byte of {@code bytes}: one write may take only part of what it is given. */
  static void writeFully(WritableByteChannel channel, ByteBuffer bytes) throws IOException {
    while (bytes.hasRemaining()) {
      channel.write(bytes);
    }
  }

  /**
   * Writes beside the file and moves into place, so a write that fails leaves a file it would
   * replace as it was. A replaced file keeps its permissions, and a link is written through to
   * the file it names.
   */
  static void write(Path destination, String text) throws IOException {
    boolean replaces = Files.exists(destination);
    Path file = replaces ? destination.toRealPath() : destination.toAbsolutePath();
    Path written = file.resolveSibling(file.getFileName() + "." + UUID.randomUUID() + ".part");
    try {
      // A new file takes the permissions any file the user creates does, not a temporary file's;
      // one that replaces a file is never readable by more than that file was.
      PosixFileAttributeView kept = replaces ? Files.getFileAttributeView(file, PosixFileAttributeView.class) : null;
      Set<PosixFilePermission> permissions = kept == null ? null : kept.readAttributes().permissions();
      FileAttribute<?>[] created =
          permissions == null ? new FileAttribute<?>[0] : new FileAttribute<?>[] {PosixFilePermissions.asFileAttribute(permissions)};
      // Written through the channel that created it, which a read-only file's permissions do not close.
      try (SeekableByteChannel channel =
          Files.newByteChannel(written, Set.of(StandardOpenOption.CREATE_NEW, StandardOpenOption.WRITE), created)) {
        writeFully(channel, StandardCharsets.UTF_8.newEncoder().encode(CharBuffer.wrap(text)));
      }
      // The creation mask may have narrowed them.
      if (permissions != null) Files.setPosixFilePermissions(written, permissions);
      try {
        Files.move(written, file, StandardCopyOption.REPLACE_EXISTING, StandardCopyOption.ATOMIC_MOVE);
      } catch (AtomicMoveNotSupportedException unsupported) {
        Files.move(written, file, StandardCopyOption.REPLACE_EXISTING);
      }
    } finally {
      Files.deleteIfExists(written);
    }
  }

  /** The `.sysml` file to write (the extension is added to any other name), confirmed when it exists; empty when the user backs out. */
  private static Optional<Path> chooseDestination(Puller.Result branch) {
    JFileChooser chooser = new JFileChooser();
    chooser.setDialogTitle(TITLE);
    chooser.setFileFilter(new FileNameExtensionFilter("SysML v2 text (*.sysml)", "sysml"));
    chooser.setSelectedFile(new File(fileName(branch)));
    while (true) {
      if (chooser.showSaveDialog(Application.getInstance().getMainFrame()) != JFileChooser.APPROVE_OPTION) {
        return Optional.empty();
      }
      Path destination = chooser.getSelectedFile().toPath();
      String name = destination.getFileName().toString();
      if (!name.toLowerCase(Locale.ROOT).endsWith(SYSML_EXTENSION)) {
        destination = destination.resolveSibling(name + SYSML_EXTENSION);
      }
      if (!Files.exists(destination)) return Optional.of(destination);
      int overwrite = JOptionPane.showConfirmDialog(
          Application.getInstance().getMainFrame(), destination + " exists. Replace it?", TITLE,
          JOptionPane.YES_NO_CANCEL_OPTION);
      if (overwrite == JOptionPane.YES_OPTION) return Optional.of(destination);
      if (overwrite != JOptionPane.NO_OPTION) return Optional.empty();
    }
  }

  /** A file name from the project's name on the server, else its id, without what a file name cannot hold. */
  static String fileName(Puller.Result branch) {
    String stem = (branch.projectName().isBlank() ? branch.project() : branch.projectName())
        .replaceAll("[^\\p{L}\\p{N}._-]+", "_");
    return (stem.isBlank() || stem.chars().allMatch(c -> c == '_' || c == '.') ? "pulled" : stem) + SYSML_EXTENSION;
  }
}
