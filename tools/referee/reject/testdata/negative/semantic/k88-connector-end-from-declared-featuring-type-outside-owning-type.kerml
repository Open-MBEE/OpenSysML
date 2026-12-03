// Invalid: a connector end reference-subsets its related feature, whose owning type stays one of its featuring types beside the ones it declares, so an end in a type that conforms to the declared featuring type but not to the owning type is not accessible (KerML 8.3.3.3.10 validateSubsettingFeaturingTypes over the ReferenceSubsetting of 8.3.3.3.9, with 8.3.3.3.4 isFeaturedWithin and checkFeatureFeatureMembershipTypeFeaturing, and 8.3.4.5.3 checkConnectorTypeFeaturing; pilot validateConnectorTypeFeaturing).
package K88ConnectorEndFromDeclaredFeaturingTypeOutsideOwningType {
    classifier T;
    class A { feature g featured by T; }
    classifier B specializes T { feature y; connector from y to A::g; }
}
