Emojibase shortcode snapshot

Source: emojibase-data@17.0.0 (https://emojibase.dev/)
Package: https://registry.npmjs.org/emojibase-data/-/emojibase-data-17.0.0.tgz
License: MIT; the upstream LICENSE is included unchanged.

shortcodes.json is a derived snapshot, not an unchanged upstream file. It maps
all 1,972 names and aliases in en/shortcodes/iamcal.json to the matching hexcode's
emoji field in en/data.json, including skin variants. Unicode characters,
variation selectors and multi-codepoint sequences are preserved verbatim.
Labels, tags, grouping and other picker metadata are omitted.

The snapshot is minified JSON with a trailing newline. It is loaded only when
an application icon contains a shortcode. No generation script or build step
is required. When updating the snapshot, update this source note and LICENSE,
and verify every shortcode against the corresponding official data.

Upstream file SHA-256 checksums:
en/data.json:
  ed014f1049bd370c5794f815850156196ac382850f51c3e9f6a9e83553fb3f01
en/shortcodes/iamcal.json:
  b1952bd90cb8580224434eaf8f1911265d23a78c7ed36f39f8590c90847443eb
