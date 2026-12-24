# Changelog

## [1.2.0](https://github.com/piouPiouM/ouvrir/compare/v1.1.0...v1.2.0) (2026-12-24)


### Features

* complete application names in the shell and in the editor ([#29](https://github.com/piouPiouM/ouvrir/issues/29)) ([48e675e](https://github.com/piouPiouM/ouvrir/commit/48e675e82a9d142a85249e93abf163f1b57ec030b71adaa7c9fa4c695f356850))
* **config:** name applications by a short key, and add ouvrir migrate ([#32](https://github.com/piouPiouM/ouvrir/issues/32)) ([41ef7a1](https://github.com/piouPiouM/ouvrir/commit/41ef7a103b593ffa52a4c5161ba522749339865e0b17f87835b1d835c5fd4037))
* **pick:** suggest the installed applications missing from the configuration ([#30](https://github.com/piouPiouM/ouvrir/issues/30)) ([3e73352](https://github.com/piouPiouM/ouvrir/commit/3e733523008563462a36a28c19bd46700bd25cb3711311650d1f9c7c91f25fd5))
* **scan:** remove the applications unticked in the list ([#31](https://github.com/piouPiouM/ouvrir/issues/31)) ([eb0d075](https://github.com/piouPiouM/ouvrir/commit/eb0d0755ee67d61c42afb5a6c27dff12d7fb607894ed07615693ed61c134e256))

## [1.1.0](https://github.com/piouPiouM/ouvrir/compare/v1.0.0...v1.1.0) (2026-12-20)


### Features

* add the info command to find MIME types and applications ([9ef2b2d](https://github.com/piouPiouM/ouvrir/commit/9ef2b2d8195ffa9f0b1b3afb09e4ca45b9c03c679866370c50aa4fbdd58e2312))
* **config:** add an alias to applications, to use in rules ([7651490](https://github.com/piouPiouM/ouvrir/commit/76514900142c78c6fc44c215cab28722e6dc1b58e1abb0f37054e4806c90356a))
* **genlogo:** generate SVG logos with embedded fonts ([#19](https://github.com/piouPiouM/ouvrir/issues/19)) ([09ce2ad](https://github.com/piouPiouM/ouvrir/commit/09ce2ad1e9e0d992891ea65be5b6f25640eb6d12517cee1b729af29405fa4e47))
* **init:** name applications as the menus do ([8e8e193](https://github.com/piouPiouM/ouvrir/commit/8e8e19345ae29f658619fa64cdc72210fd8f559d241b7660bfa46463231bb27d))
* open all the files at once ([a86d86a](https://github.com/piouPiouM/ouvrir/commit/a86d86ae0849ce419d90f8f566b81856a1d1273d6f57a8d9f3465ba32f8186f5))
* open with a given application, and print the picks as JSON ([1b6fbdc](https://github.com/piouPiouM/ouvrir/commit/1b6fbdc8ba8a9c13c6f0971687f527ce066c909da6d519dcfd6a94a80f5d8fab))
* **picker:** highlight the whole current line ([f6e9821](https://github.com/piouPiouM/ouvrir/commit/f6e98213fefc05b725a1371cd9a66dedc759ec0527e9df28a9af2c1a32d4b0e4))


### Bug Fixes

* align the columns of names that are not plain ASCII ([7f23a80](https://github.com/piouPiouM/ouvrir/commit/7f23a80280ed24b248948fe90794c35faed88021ba7081bded08932cde4f020f))
* bump Go to 1.26.12 (GO-2026-6088) ([9256b1c](https://github.com/piouPiouM/ouvrir/commit/9256b1c5587771f747dbed9c60efd20a2511b0c21b221daead57ebada02eb62f))
* find more applications, and keep links and modes when saving ([3cedcb5](https://github.com/piouPiouM/ouvrir/commit/3cedcb5a7cd992fdfef6ffd1efe74d38f1312bd5c12c18b4cd5bd4e78716fc36))
* write long lists of init on several lines ([26624da](https://github.com/piouPiouM/ouvrir/commit/26624dab29f7e6dd713567a862a884af1628ed78d0ff38d3664448d9b5aa7124))

## 1.0.0 (2026-12-19)


### Features

* initial release of ouvrir ([4e0e209](https://github.com/piouPiouM/ouvrir/commit/4e0e209e08ab33d0ee7606520a728d25d9ab3ed51342bbdb3a7e7ff9db2ad6d4))
* work on any Linux desktop and say why an app is missing ([#9](https://github.com/piouPiouM/ouvrir/issues/9)) ([a3943f4](https://github.com/piouPiouM/ouvrir/commit/a3943f458512b30f7e78b53d261dd097639374927c29fba5d70e667a63335dd5))


### Bug Fixes

* make the picker readable and open DBusActivatable desktop entries ([#8](https://github.com/piouPiouM/ouvrir/issues/8)) ([c223c45](https://github.com/piouPiouM/ouvrir/commit/c223c45ec1c9d92b6c498d6526869d1ed7a35e315b68f36ac367dc9813e915bf))
