- **Fixed the Rust client ignoring a stated `SourcesOptions::keep`.** `parse_sources` now refuses
  a stated `keep` as an invalid request, because its request cannot carry the flag, instead of
  answering an ordinary kept parse.
