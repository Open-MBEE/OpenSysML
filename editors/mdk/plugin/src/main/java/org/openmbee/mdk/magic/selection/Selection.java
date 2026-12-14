package org.openmbee.mdk.magic.selection;

import java.util.Objects;
import java.util.Optional;
import java.util.function.Consumer;
import java.util.function.Supplier;
import org.openmbee.mdk.magic.identity.IdentityResolver;
import org.openmbee.mdk.magic.model.ModelElement;
import org.openmbee.mdk.magic.model.ModelPath;
import org.openmbee.mdk.magic.source.ModelSource;

/**
 * A runnable selection: the subject, the path it runs on, how to export and map it back, and how
 * SysML v2 text is read into its project where the host can.
 */
public record Selection(
    ModelElement subject,
    ModelPath path,
    Supplier<ModelSource> export,
    Supplier<IdentityResolver> index,
    Optional<Consumer<String>> importText) {
  public Selection {
    Objects.requireNonNull(subject);
    Objects.requireNonNull(path);
    Objects.requireNonNull(export);
    Objects.requireNonNull(index);
    Objects.requireNonNull(importText);
  }
}
