// Invalid: a feature no type owns keeps the featuring types of the first feature it chains beside the one a `featuring` declaration of its own names, and Feature::isFeaturedWithin asks for all of them, so a reference from a type that conforms to the declared type but not to the chained feature's owner is not accessible (KerML 8.3.3.3.4 deriveFeatureFeaturingType and isFeaturedWithin, 8.3.3.3.10 validateSubsettingFeaturingTypes over the implied Subsetting of 8.3.4.8.5 checkFeatureReferenceExpressionResultSpecialization; pilot validateSubsettingFeaturingTypes).
package K89ReferenceToChainFeaturedByStandaloneFeaturingOutsideChainedFeaturesType {
    classifier T;
    class A { feature a { feature b; } }
    class H { member feature c chains A::a.b; }
    featuring H::c by T;
    classifier B specializes T { feature v = H::c; }
}
