// Invalid: a feature that gains a featuring type by a `featuring` declaration of its own can access what that type features only when the type is compatible with every featuring type of the feature it names, and here the named feature is also featured by its owning type (KerML 8.3.3.3.10 validateSubsettingFeaturingTypes over the implied Subsetting of 8.3.4.8.5 checkFeatureReferenceExpressionResultSpecialization, with 8.3.3.3.4 canAccess, isFeaturedWithin and checkFeatureFeatureMembershipTypeFeaturing; pilot validateSubsettingFeaturingTypes).
package K86ReferenceByFeatureGainingFeaturingTypeToFeatureAlsoFeaturedByOwner {
    classifier T;
    class A { feature g featured by T; }
    classifier B { feature v = A::g; }
    featuring B::v by T;
}
