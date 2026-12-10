// Invalid: a feature its owning type features is also featured by the type a `featuring` declaration of its own names, and Feature::isFeaturedWithin asks for all of its featuring types, so a reference from the owning type, which does not conform to the declared one, is not accessible (KerML 8.3.3.3.10 validateSubsettingFeaturingTypes over the implied Subsetting of 8.3.4.8.5 checkFeatureReferenceExpressionResultSpecialization, with 8.3.3.3.4 isFeaturedWithin and deriveFeatureFeaturingType; pilot validateSubsettingFeaturingTypes, which accepts the declaration of its own at the pin, so this case lands in ours-only-rejects).
package K85ReferenceFromOwningTypeToFeatureFeaturedByStandaloneFeaturing {
    classifier T;
    class A { feature g; feature v = g; }
    featuring A::g by T;
}
