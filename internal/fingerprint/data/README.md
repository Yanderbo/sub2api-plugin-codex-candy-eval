# Dubias (LM Fingerprint Detector)

The scoring code and embedded reference bank are pinned to
[Ikaleio/dubias at a948d008](https://github.com/Ikaleio/dubias/tree/a948d008d14359abe101cb0945b7f27c524a62ba)
(`sdk/go` v0.4.0, reference bank built at `2026-12-18T17:45:14.810Z`, 84 models)
under the MIT license.

- `shared_detector.bin.gz` is gzip-compressed from upstream `data/shared_detector.bin` (`sha256:fcb574e118f6ed1a5d60594284125d9fa9c69ff1dc286b7b94fd7bf162646fd2`) so it embeds cleanly inside multi-platform plugin binaries and is lazily inflated on first use.
- `templates.json` matches upstream `sdk/go/templates.json` (`sdk/conformance/templates.json`).
- `models.json` stores `{schema, detector_schema, built_at, detector_sha256, models}` from `bundle.json` (`https://lm.ikale.io/data/bundle.json`).
- Conformance fixtures in `../testdata/analyze.json` and `../testdata/parse.json` match `sdk/conformance/` from the same revision.
