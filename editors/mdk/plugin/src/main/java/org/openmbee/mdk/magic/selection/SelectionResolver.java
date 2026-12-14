package org.openmbee.mdk.magic.selection;

import com.nomagic.magicdraw.core.Project;
import com.nomagic.uml2.ext.magicdraw.classes.mdkernel.Element;
import java.util.Optional;
import org.openmbee.mdk.magic.cameo.CameoElements;
import org.openmbee.mdk.magic.export.V1Exporter;
import org.openmbee.mdk.magic.model.ModelPath;
import org.openmbee.mdk.magic.model.PathSelector;

/** Decides whether a browser or diagram selection can run, and on which model path. */
public final class SelectionResolver {
  private final boolean textualService;

  public SelectionResolver() {
    this(PathSelector.textualServiceOnClasspath());
  }

  SelectionResolver(boolean textualService) {
    this.textualService = textualService;
  }

  public Optional<Selection> resolve(Project project, Object selected) {
    if (selected instanceof Element element) {
      return CameoElements.modelElement(element).map(subject -> new Selection(
          subject, ModelPath.V1_MDZIP,
          () -> V1Exporter.export(project),
          () -> CameoElements.index(project.getPrimaryModel()),
          Optional.empty()));
    }
    return textualService ? V2Selections.resolve(selected) : Optional.empty();
  }
}
