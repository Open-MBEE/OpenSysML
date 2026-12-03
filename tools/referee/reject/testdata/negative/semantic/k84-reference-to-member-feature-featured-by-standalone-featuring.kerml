// Invalid: a feature a type holds as a `member` is not featured by that type, so a `featuring` declaration of its own states its only featuring type, and a reference from a type that does not conform to it is not accessible (KerML 8.3.3.3.10 validateSubsettingFeaturingTypes over the implied Subsetting of 8.3.4.8.5 checkFeatureReferenceExpressionResultSpecialization and 8.3.3.3.4 deriveFeatureFeaturingType; pilot validateSubsettingFeaturingTypes, which accepts the declaration of its own at the pin, so this case lands in ours-only-rejects).
package K84ReferenceToMemberFeatureFeaturedByStandaloneFeaturing {
    classifier T;
    class A { member feature g; }
    featuring A::g by T;
    class B { feature v = A::g; }
}
