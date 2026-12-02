# Package
version       = "0.1.0"
author        = "x"
requires "nim >= 1.6.0", "jester >= 0.5.0"
requires "karax == 1.2.3"   # pinned
requires(
  "chronicles#head")
requires "https://github.com/a/b.git"
requires "bare",
         "multi > 1.0",
         "last"
# requires "commented"
when defined(windows):
  requires "winim >= 3.0"
requires "nim == 2.0.0"
description = "requires \"not-a-dep\""
