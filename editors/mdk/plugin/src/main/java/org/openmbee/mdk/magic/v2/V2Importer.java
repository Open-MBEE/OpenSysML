package org.openmbee.mdk.magic.v2;

import com.dassault_systemes.modeler.foundation.project.ModelElementProject;
import com.dassault_systemes.modeler.kerml.model.kerml.Element;
import com.dassault_systemes.modeler.magic.sysml.textual.SysMLTextualNotationService;

/** Reads SysML v2 text into a v2 project through the tool's own textual import. */
public final class V2Importer {
  private V2Importer() {}

  /** Imports {@code text} into the project that holds {@code element}. */
  public static void importText(Element element, String text) {
    ModelElementProject project = ModelElementProject.getProject(element);
    if (project == null) {
      throw new IllegalStateException(element.getQualifiedName() + " belongs to no project to import into");
    }
    SysMLTextualNotationService.importTextual(project, text);
  }
}
