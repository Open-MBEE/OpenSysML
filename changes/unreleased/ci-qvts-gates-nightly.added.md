- **The gates of Open-MBEE/qvts run against `develop` each night.** `.github/workflows/qvts-gates.yml`
  builds `sysml` from `develop`, fetches QVTS at a pinned, checksummed commit and runs its 23 gates,
  so a change that moves what QVTS records is seen the next night. It runs on `develop` only, never
  on a pull request or in the merge queue, and is not a required check
  ([QVTS gates](../../docs/project/qvts-gates.md)).
