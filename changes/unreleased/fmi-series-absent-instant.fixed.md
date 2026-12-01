- **Fixed a trajectory accepting an absent sample time.** A runner that answers `null` for an
  instant is now refused as a malformed reply instead of having it read as time zero.
