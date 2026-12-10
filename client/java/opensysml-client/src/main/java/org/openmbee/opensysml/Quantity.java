package org.openmbee.opensysml;

import java.util.List;
import java.util.Objects;
import java.util.Optional;

/**
 * A magnitude and the measurement reference it is expressed in.
 *
 * <p>The magnitude keeps {@code Integer} and {@code Real} apart the way {@link Value} does: it is a
 * {@link Long} or, beyond {@code long}, a {@link java.math.BigInteger} for an {@code Integer}, a
 * {@link Rational} for an exact {@code Rational} no {@code double} holds, and a {@link Double} for a
 * {@code Real}, never converted on the way in.
 *
 * @param magnitude the magnitude, a {@link Long}, {@link java.math.BigInteger}, {@link Rational} or
 *     {@link Double}
 * @param unit the unit as written ({@code "km/h"}), or empty for one never written down
 * @param reduction what the unit reduces to, absent when the service sent none
 * @param valueType qualified name of the quantity value type the service holds the quantity as
 *     ({@code "ISQThermodynamics::EnergyValue"}), absent for none; sent back, it is kept, so a
 *     sibling type still refuses the quantity
 */
public record Quantity(
    Number magnitude,
    Optional<String> unit,
    Optional<UnitTerm> reduction,
    Optional<String> valueType) {

  /**
   * Creates a quantity.
   *
   * @param magnitude the magnitude, a {@link Long}, a {@link java.math.BigInteger} beyond {@code
   *     long}, a {@link Rational}, or a {@link Double}
   * @param unit the unit as written, absent when unnamed
   * @param reduction the unit's reduction to base units, absent when the service sent none
   * @param valueType the quantity value type it is held as, absent for none
   */
  public Quantity {
    Objects.requireNonNull(magnitude, "magnitude");
    Objects.requireNonNull(unit, "unit");
    Objects.requireNonNull(reduction, "reduction");
    Objects.requireNonNull(valueType, "valueType");
    if (magnitude instanceof java.math.BigInteger big) {
      if (big.bitLength() < 64) {
        throw new IllegalArgumentException(
            "a magnitude within long is a Long, not a BigInteger: " + magnitude);
      }
    } else if (!(magnitude instanceof Long)
        && !(magnitude instanceof Rational)
        && !(magnitude instanceof Double)) {
      throw new IllegalArgumentException(
          "magnitude must be a Long, a BigInteger, a Rational or a Double: " + magnitude);
    }
  }

  /**
   * Creates a quantity held as no quantity value type, as one a caller builds is.
   *
   * @param magnitude the magnitude, as the canonical constructor takes it
   * @param unit the unit as written, absent when unnamed
   * @param reduction the unit's reduction to base units, absent when the service sent none
   */
  public Quantity(Number magnitude, Optional<String> unit, Optional<UnitTerm> reduction) {
    this(magnitude, unit, reduction, Optional.empty());
  }

  /**
   * Whether the magnitude is an {@code Integer} rather than a {@code Real}.
   *
   * @return {@code true} for an integral magnitude
   */
  public boolean isIntegral() {
    return magnitude instanceof Long || magnitude instanceof java.math.BigInteger;
  }

  /**
   * Whether the magnitude is exact, an {@code Integer} or a {@code Rational}, rather than a {@code
   * Real}.
   *
   * @return {@code true} for an integral or rational magnitude
   */
  public boolean isExact() {
    return isIntegral() || magnitude instanceof Rational;
  }

  /**
   * One base unit of a reduction, raised to an exponent.
   *
   * @param unitId identity of the base unit: its FQN ({@code "SI::metre"}), or a library unit's
   *     element id where the model declares a unit under that FQN
   * @param exponent the exponent it is raised to
   */
  public record UnitFactor(String unitId, double exponent) {
    /**
     * Creates a unit factor.
     *
     * @param unitId FQN of the base unit, never {@code null}
     * @param exponent the exponent
     */
    public UnitFactor {
      Objects.requireNonNull(unitId, "unitId");
    }
  }

  /**
   * A unit reduced to a scale factor over base units, kept as a ratio so an exact conversion
   * stays exact.
   *
   * @param scaleNumerator numerator of the scale
   * @param scaleDenominator denominator of the scale
   * @param factors the base units of the reduction
   */
  public record UnitTerm(double scaleNumerator, double scaleDenominator, List<UnitFactor> factors) {
    /**
     * Creates a unit term, copying the factors.
     *
     * @param scaleNumerator numerator of the scale
     * @param scaleDenominator denominator of the scale
     * @param factors the base units, never {@code null}
     */
    public UnitTerm {
      factors = List.copyOf(factors);
    }
  }
}
