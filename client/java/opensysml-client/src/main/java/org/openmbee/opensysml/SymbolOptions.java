package org.openmbee.opensysml;

import java.util.List;
import java.util.Objects;

/**
 * What a symbol lookup asks the service for beyond the symbol itself.
 *
 * @param includeLibraryMembers list the members inherited from standard-library content too,
 *     which the service otherwise leaves out and counts in {@link Symbol#withheldLibraryMembers()}
 * @param byReportedId with {@link Lookup#EITHER} only: take the string as one the service
 *     reported (a symbol's id, a child's, a member's) rather than resolving it from the root
 *     namespace; a declared name still comes first
 * @param lookup what the string names; {@link Lookup#EITHER} is the legacy form
 * @param properties the metamodel properties to derive on the symbol, by their specification
 *     names ({@code ownedMember}, {@code sourceFeature}); nothing is derived when empty
 * @param includeImplied derive {@code properties} over the model with its implied relationships
 * @param allSupertypes list every direct and indirect supertype in {@link Symbol#allSupertypes()}
 * @param memberOf the id of the type the symbol is read as a member of, empty for none: a feature
 *     then states its direction ({@code "direction"} in {@link Symbol#metadata()}) relative to
 *     that type, reversed where a conjugated port typing lies between
 */
public record SymbolOptions(
    boolean includeLibraryMembers,
    boolean byReportedId,
    Lookup lookup,
    List<String> properties,
    boolean includeImplied,
    boolean allSupertypes,
    String memberOf) {
  /**
   * Creates the options, copying the property names.
   *
   * @param includeLibraryMembers whether to list the inherited standard-library members
   * @param byReportedId whether the string is one the service reported
   * @param lookup what the string names
   * @param properties the metamodel properties to derive
   * @param includeImplied whether to derive over the implied relationships too
   * @param allSupertypes whether to list the supertype closure
   * @param memberOf the id of the type the symbol is read as a member of, empty for none
   */
  public SymbolOptions {
    Objects.requireNonNull(lookup, "lookup");
    Objects.requireNonNull(memberOf, "memberOf");
    properties = List.copyOf(properties);
  }

  /**
   * Options reading the symbol as a member of no type.
   *
   * @param includeLibraryMembers whether to list the inherited standard-library members
   * @param byReportedId whether the string is one the service reported
   * @param lookup what the string names
   * @param properties the metamodel properties to derive
   * @param includeImplied whether to derive over the implied relationships too
   * @param allSupertypes whether to list the supertype closure
   */
  public SymbolOptions(
      boolean includeLibraryMembers,
      boolean byReportedId,
      Lookup lookup,
      List<String> properties,
      boolean includeImplied,
      boolean allSupertypes) {
    this(includeLibraryMembers, byReportedId, lookup, properties, includeImplied, allSupertypes, "");
  }

  /**
   * Options deriving nothing.
   *
   * @param includeLibraryMembers whether to list the inherited standard-library members
   * @param byReportedId whether the string is one the service reported
   * @param lookup what the string names
   */
  public SymbolOptions(boolean includeLibraryMembers, boolean byReportedId, Lookup lookup) {
    this(includeLibraryMembers, byReportedId, lookup, List.of(), false, false, "");
  }

  /**
   * Options of the legacy form, one string for either kind.
   *
   * @param includeLibraryMembers whether to list the inherited standard-library members
   * @param byReportedId whether the string is one the service reported
   */
  public SymbolOptions(boolean includeLibraryMembers, boolean byReportedId) {
    this(includeLibraryMembers, byReportedId, Lookup.EITHER);
  }

  /**
   * Options resolving a qualified name.
   *
   * @param includeLibraryMembers whether to list the inherited standard-library members
   */
  public SymbolOptions(boolean includeLibraryMembers) {
    this(includeLibraryMembers, false, Lookup.EITHER);
  }

  /**
   * The service's default: standard-library members counted, not listed, the id resolved as a
   * qualified name.
   *
   * @return the default options
   */
  public static SymbolOptions defaults() {
    return new SymbolOptions(false, false, Lookup.EITHER);
  }

  /**
   * The same lookup, listing or counting the inherited standard-library members.
   *
   * @param include whether to list them
   * @return options with the choice
   */
  public SymbolOptions withLibraryMembers(boolean include) {
    return new SymbolOptions(
        include, byReportedId, lookup, properties, includeImplied, allSupertypes, memberOf);
  }

  /**
   * The same lookup, by an id the service reported or by qualified name.
   *
   * @param reported whether the id is one the service reported
   * @return options with the choice
   */
  public SymbolOptions byReportedId(boolean reported) {
    return new SymbolOptions(
        includeLibraryMembers, reported, lookup, properties, includeImplied, allSupertypes, memberOf);
  }

  /**
   * The same lookup, stating what the string names.
   *
   * @param kind a qualified name, an element id, or either
   * @return options with the choice
   */
  public SymbolOptions lookup(Lookup kind) {
    return new SymbolOptions(
        includeLibraryMembers,
        byReportedId,
        Objects.requireNonNull(kind, "kind"),
        properties,
        includeImplied,
        allSupertypes,
        memberOf);
  }

  /**
   * The same lookup, deriving the named metamodel properties on the symbol.
   *
   * @param names the properties' specification names
   * @return the options
   */
  public SymbolOptions withProperties(List<String> names) {
    return new SymbolOptions(
        includeLibraryMembers, byReportedId, lookup, names, includeImplied, allSupertypes, memberOf);
  }

  /**
   * The same lookup, deriving its properties with or without the implied relationships. With
   * properties named, including them needs {@link Capabilities#ELEMENT_PROPERTIES_IMPLIED}.
   *
   * @param implied whether to include the implied relationships
   * @return the options
   */
  public SymbolOptions withImplied(boolean implied) {
    return new SymbolOptions(
        includeLibraryMembers, byReportedId, lookup, properties, implied, allSupertypes, memberOf);
  }

  /**
   * The same lookup, listing or leaving out every direct and indirect supertype.
   *
   * @param all whether to list the supertype closure
   * @return the options
   */
  public SymbolOptions withAllSupertypes(boolean all) {
    return new SymbolOptions(
        includeLibraryMembers, byReportedId, lookup, properties, includeImplied, all, memberOf);
  }

  /**
   * The same lookup, reading the symbol as a member of a type: a feature then states its direction
   * relative to that type, as KerML {@code Type::directionOf} gives it, reversed where a conjugated
   * port typing lies between. Needs {@link Capabilities#SYMBOL_MEMBER_DIRECTION}.
   *
   * @param typeId the id of the type, as the service reported it; empty for none
   * @return the options
   */
  public SymbolOptions asMemberOf(String typeId) {
    return new SymbolOptions(
        includeLibraryMembers,
        byReportedId,
        lookup,
        properties,
        includeImplied,
        allSupertypes,
        Objects.requireNonNull(typeId, "typeId"));
  }

  /**
   * Whether the lookup asks the service to derive anything.
   *
   * @return true when properties, implied relationships or the supertype closure are asked for
   */
  public boolean derives() {
    return !properties.isEmpty() || includeImplied || allSupertypes;
  }
}
