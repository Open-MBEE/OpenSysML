package org.openmbee.opensysml;

import java.util.Arrays;
import java.util.List;
import java.util.Objects;
import java.util.Optional;

/**
 * What one metamodel operation returned for an element: {@link Model#invokeOperation} evaluates
 * an operation the KerML or SysML metamodel declares ({@code specializes}, {@code allSupertypes},
 * {@code inheritedMemberships}, {@code resolve}, ...) by its specification name, over the model
 * with its implied relationships included.
 *
 * @param element the element the operation was invoked on
 * @param name the operation's specification name
 * @param definingClass the metaclass declaring the operation; empty when the element's metaclass
 *     declares no such operation
 * @param many whether the operation returns a collection
 * @param values the returned values in order; empty for an empty collection or null
 * @param unsupported why there is no answer: the metaclass declares no such operation, the
 *     arguments do not fit its parameters, or OpenSysML cannot evaluate it for the element; empty
 *     when the operation is answered
 * @param excludedDocuments the documents the model was read without
 */
public record OperationResult(
    ElementRef element,
    String name,
    String definingClass,
    boolean many,
    List<ElementProperties.PropertyValue> values,
    String unsupported,
    List<ElementProperties.ExcludedDocument> excludedDocuments) {
  /** Creates a result, copying the values and the excluded documents. */
  public OperationResult {
    Objects.requireNonNull(element, "element");
    Objects.requireNonNull(name, "name");
    Objects.requireNonNull(definingClass, "definingClass");
    Objects.requireNonNull(unsupported, "unsupported");
    values = List.copyOf(values);
    excludedDocuments = List.copyOf(excludedDocuments);
  }

  /**
   * Whether the operation was answered, with or without values.
   *
   * @return whether {@link #unsupported} is empty
   */
  public boolean supported() {
    return unsupported.isEmpty();
  }

  /**
   * The one value of a single-valued result.
   *
   * @return the first value, absent when the operation returned null
   */
  public Optional<ElementProperties.PropertyValue> value() {
    return values.stream().findFirst();
  }

  /**
   * The element references among the returned values, in order.
   *
   * @return the referenced elements
   */
  public List<ElementRef> elements() {
    return values.stream()
        .filter(ElementProperties.PropertyValue.Element.class::isInstance)
        .map(value -> ((ElementProperties.PropertyValue.Element) value).element())
        .toList();
  }

  /**
   * The value of one parameter of an operation, by the parameter's specification name. A
   * parameter given no argument is null, or empty for a collection.
   *
   * @param name the parameter's specification name ({@code supertype}, {@code excludeImplied})
   * @param values the values: one for a single-valued parameter, any number for a collection
   */
  public record Argument(String name, List<ElementProperties.PropertyValue> values) {
    /** Creates an argument, copying the values. */
    public Argument {
      Objects.requireNonNull(name, "name");
      values = List.copyOf(values);
    }

    /**
     * Elements as an argument, each named by its qualified name or by the id an {@link
     * ElementRef} carried.
     *
     * @param name the parameter's specification name
     * @param elements the qualified names or ids
     * @return the argument
     */
    public static Argument elements(String name, String... elements) {
      return new Argument(
          name,
          Arrays.stream(elements)
              .<ElementProperties.PropertyValue>map(
                  element ->
                      new ElementProperties.PropertyValue.Element(new ElementRef(element, "", "")))
              .toList());
    }

    /**
     * A Boolean argument.
     *
     * @param name the parameter's specification name
     * @param value the truth value
     * @return the argument
     */
    public static Argument bool(String name, boolean value) {
      return new Argument(name, List.of(new ElementProperties.PropertyValue.Bool(value)));
    }

    /**
     * A String argument, or an enumeration literal ({@code public}, {@code in}).
     *
     * @param name the parameter's specification name
     * @param value the text
     * @return the argument
     */
    public static Argument text(String name, String value) {
      return new Argument(name, List.of(new ElementProperties.PropertyValue.Text(value)));
    }

    /**
     * An Integer argument; an unbounded upper bound ({@code *}) is {@code -1}.
     *
     * @param name the parameter's specification name
     * @param value the integer
     * @return the argument
     */
    public static Argument integer(String name, long value) {
      return new Argument(name, List.of(new ElementProperties.PropertyValue.Integer(value)));
    }
  }
}
