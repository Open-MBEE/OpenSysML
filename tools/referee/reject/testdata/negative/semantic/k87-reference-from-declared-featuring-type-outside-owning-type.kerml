// Invalid: the owning type of a feature stays one of its featuring types beside the ones it declares, and Feature::isFeaturedWithin asks for all of them, so a reference from a type that conforms to the declared featuring type but not to the owning type is not accessible (KerML 8.3.3.3.10 validateSubsettingFeaturingTypes over the implied Subsetting of 8.3.4.8.5 checkFeatureReferenceExpressionResultSpecialization, with 8.3.3.3.4 isFeaturedWithin and checkFeatureFeatureMembershipTypeFeaturing; pilot validateSubsettingFeaturingTypes).
package K87ReferenceFromDeclaredFeaturingTypeOutsideOwningType {
    classifier T;
    class A { feature g featured by T; }
    classifier B specializes T { feature v = A::g; }
}
