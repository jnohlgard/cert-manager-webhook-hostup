# Solver testdata directory

`config.json` demonstrates the webhook solver configuration format accepted in
the `config` block of a DNS-01 webhook solver. The cert-manager ACME test
fixture can pick it up when run with `SetManifestPath`, and its values point
at the `hostup-credentials` Secret that the conformance test creates.
