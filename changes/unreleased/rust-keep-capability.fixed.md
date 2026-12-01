- **Fixed the Rust client ignoring a stated `SourcesOptions::keep`.** `parse_sources` now
  requires the `parse_sources_keep` capability whenever `keep` is set, so a service that cannot
  honor it refuses the call instead of answering an ordinary kept parse.
