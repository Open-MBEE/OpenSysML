// Invalid: a connector end reference-subsets its related feature, so the related feature must be accessible from the connector's featuring types, a featuring type stated by a `featuring` declaration of its own included (KerML 8.3.3.3.10 validateSubsettingFeaturingTypes over the ReferenceSubsetting of 8.3.3.3.9 and 8.3.3.3.4 deriveFeatureFeaturingType, and 8.3.4.5.3 checkConnectorTypeFeaturing; pilot validateConnectorTypeFeaturing, which accepts the declaration of its own at the pin, so this case lands in ours-only-rejects).
package K83ConnectorEndFeaturedByStandaloneFeaturing {
    classifier T;
    feature g;
    feature h;
    featuring g by T;
    featuring h by T;
    classifier B { connector c from g to h; }
}
