module github.com/psilva261/mycel

go 1.26.1

replace 9fans.net/go v0.0.0-00010101000000-000000000000 => github.com/psilva261/go v0.0.0-20210805155101-6b9925e0d807

replace 9fans.net/go v0.0.2 => github.com/psilva261/go v0.0.0-20210805155101-6b9925e0d807

replace github.com/mjl-/duit v0.0.0-20200330125617-580cb0b2843f => github.com/psilva261/duit v0.0.0-20210802155600-7e8fedefa7ba

exclude github.com/hanwen/go-fuse v1.0.0

exclude github.com/hanwen/go-fuse/v2 v2.0.3

exclude github.com/hanwen/go-fuse/v2 v2.1.0

require (
	9fans.net/go v0.0.2
	github.com/andybalholm/cascadia v1.3.1
	github.com/dop251/goja v0.0.0-20261030192516-032d024709ca
	github.com/evanw/esbuild v0.27.2
	github.com/kjk/flex v0.0.0-20171203210503-ed34d6b6a425
	github.com/knusbaum/go9p v1.18.0
	github.com/mjl-/duit v0.0.0-20200330125617-580cb0b2843f
	github.com/psilva261/go-libtab v0.0.0
	github.com/srwiley/oksvg v0.0.0-20220731023508-a61f04f16b76
	github.com/srwiley/rasterx v0.0.0-20220730225603-2ab79fcdd4ef
	github.com/tdewolff/parse/v2 v2.5.26
	github.com/tetratelabs/wazero v1.12.0
	golang.org/x/image v0.25.0
	golang.org/x/net v0.55.0
	golang.org/x/text v0.43.0
)

require golang.org/x/crypto v0.53.0

require github.com/dlclark/regexp2/v2 v2.12.0 // indirect

require (
	github.com/Plan9-Archive/libauth v0.0.0-20180917063427-d1ca9e94969d
	github.com/antchfx/xmlquery v1.5.0
	github.com/antchfx/xpath v1.3.5 // indirect
	github.com/emersion/go-sasl v0.0.0-20200509203442-7bfe0ed36a21 // indirect
	github.com/fhs/mux9p v0.3.1 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/golang/groupcache v0.0.0-20210331224755-41bb18bfe9da // indirect
	github.com/google/pprof v0.0.0-20230207041349-798e818bf904 // indirect
	github.com/mattn/go-sqlite3 v1.14.42
	golang.org/x/sys v0.46.0 // indirect
)

replace github.com/psilva261/go-libtab v0.0.0 => /home/scott/Repo/go-libtab

replace github.com/dop251/goja => github.com/kiljoy001/goja v0.0.0-20261031124934-f0dfdd168250
