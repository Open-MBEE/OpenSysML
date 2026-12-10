// Invalid: a subsetted feature must be accessible from the subsetting feature's featuring types, a featuring type stated by a `featuring` declaration of its own included (KerML 8.3.3.3.10 validateSubsettingFeaturingTypes over 8.3.3.3.4 deriveFeatureFeaturingType; pilot validateSubsettingFeaturingTypes, which accepts the declaration of its own at the pin, so this case lands in ours-only-rejects).
package K80SubsetsFeatureFeaturedByStandaloneFeaturing {
    classifier T;
    feature g;
    featuring g by T;
    classifier B { feature v subsets g; }
}
