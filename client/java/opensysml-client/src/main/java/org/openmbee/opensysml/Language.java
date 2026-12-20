package org.openmbee.opensysml;

/**
 * What inline content is written in: a textual notation, or a graph of the model, which the
 * service reads as its notation.
 */
public enum Language {
  /** SysML v2 textual notation, the default. */
  SYSML("sysml"),
  /** KerML textual notation. */
  KERML("kerml"),
  /** The Systems Modeling API's JSON element form, a graph of the model. */
  API_JSON("api-json"),
  /** RDF Turtle, a graph of the model. */
  TURTLE("ttl");

  private final String wireName;

  Language(String wireName) {
    this.wireName = wireName;
  }

  /**
   * The name the service knows this language by.
   *
   * @return the wire name ({@code "sysml"}, {@code "kerml"}, {@code "api-json"} or {@code "ttl"})
   */
  public String wireName() {
    return wireName;
  }

  /**
   * Whether content in this language is a graph of the model rather than its notation, which
   * needs the {@code parse_graph_formats} capability.
   *
   * @return {@code true} for {@link #API_JSON} and {@link #TURTLE}
   */
  public boolean isGraph() {
    return this == API_JSON || this == TURTLE;
  }

  /**
   * Whether the service reads a file of this name as a Turtle graph, which needs the {@code
   * parse_graph_formats} capability. A {@code .json} file is a graph every service reads.
   *
   * @param path the file's path
   * @return {@code true} for a {@code .ttl} or {@code .turtle} path, in any case
   */
  public static boolean isGraphPath(String path) {
    String lower = path.toLowerCase(java.util.Locale.ROOT);
    return lower.endsWith(".ttl") || lower.endsWith(".turtle");
  }

  /**
   * The language a wire name names, defaulting to SysML for an empty one as the service does.
   *
   * @param wireName {@code "sysml"}, {@code "kerml"}, {@code "api-json"}, {@code "ttl"} or empty
   * @return the language
   * @throws IllegalArgumentException if the name is none of them
   */
  public static Language fromWireName(String wireName) {
    if (wireName == null || wireName.isEmpty() || wireName.equals(SYSML.wireName)) {
      return SYSML;
    }
    for (Language language : values()) {
      if (wireName.equals(language.wireName)) {
        return language;
      }
    }
    throw new IllegalArgumentException("no such language: " + wireName);
  }
}
