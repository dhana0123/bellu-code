-- demo-1.0-1.rockspec
package = "demo"
version = "1.0-1"
source = { url = "git+https://example.com/demo.git" }
--[[ dependencies = { "commented >= 1" } ]]
description = {
  summary = [==[ uses "dependencies = {" in text ]==],
}
dependencies = {
  "lua >= 5.1, < 5.5",
  "luasocket ~> 3.0",
  "penlight == 1.13.1",
  'lpeg',
  "dkjson >= 2.5, < 3",
  "exact 2.0-1",
  name_ .. "-suffix",
}
build_dependencies = { "luarocks-build-cpp >= 0.2" }
test_dependencies = { "busted >= 2.0" }
build = { type = "builtin", modules = { demo = "src/demo.lua" } }
