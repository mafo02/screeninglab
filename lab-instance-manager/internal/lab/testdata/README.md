# M1 benchmark evidence used by manager tests

`native-reference.zip` contains the unmodified report and all 24 referenced latency sidecars from Java reference run `benchmark-20261222T063531037Z-cd3c6a55`. The archive contains only these benchmark files and keeps their original relative paths. Tests extract it into a temporary directory and validate it against the published suite in the checkout.

`ref06-http-evidence.json` is the input and functional evidence projection from the separately executed HTTP Run `ee355b13-4289-46e2-96cf-7e4a9e77bdae`. It includes the resolved counts and fingerprints, Job definition, and independently verified outcome digest. It does not contain any native report attribution. Keep these captured HTTP inputs independent from native report values when changing the tests.
