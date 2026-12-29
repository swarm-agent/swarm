package main

import (
	"slices"
	"strings"
)

// What no program can find out by itself. If release.sh stops because of a license:
//
//   - A crate without its text: look for it in the repository of the crate, at the commit in its
//     .cargo_vcs_info.json. Put it as it is there into the folder kept, and the crate into the list below.
//     If there is none either, or it says something else than the crate, the person decides.
//   - A library in the standard library of Rust: its text goes into kept too, as std-NAME.txt. The version is in
//     library/Cargo.lock of github.com/rust-lang/rust.
//   - A compiled Go file with a notice of its own: if it names a license, put the text of that into kept, and the
//     name into named. If it is one in full that is worded in a new way, add its words to terms in notices.go.
//   - An embedded file: if it was made for Swarm it belongs into ours. If not, its license goes into a file, and both into works.

// kept is a text for crates that come without it.
type kept struct {
	crates  string
	license string // as the crates say it. If one says something else later, the text may be wrong
	file    string
	from    string
}

const beside = "app/src/finished/LICENSES.txt" // is in the app too, for swarm-app --licenses

var keep = []kept{
	{"blade-graphics blade-util", "MIT", "blade.txt", "github.com/kvark/blade"},
	{"dtor", "Apache-2.0 OR MIT", "dtor.txt", "github.com/mmastrac/rust-ctor"},
	{"earshot", "MIT OR Apache-2.0", beside, "github.com/pykeio/earshot"},
	{"gpu-alloc gpu-alloc-ash gpu-alloc-types", "MIT OR Apache-2.0", "gpu-alloc.txt", "github.com/zakarumych/gpu-alloc"},
	{"hexf-parse", "CC0-1.0", "cc0.txt", "creativecommons.org, because github.com/lifthrasiir/hexf has another license since 2023"},
	{"lyon lyon_algorithms lyon_geom lyon_path lyon_tessellation", "MIT OR Apache-2.0", "lyon.txt", "github.com/nical/lyon"},
	{"naga", "MIT OR Apache-2.0", "naga.txt", "github.com/gfx-rs/wgpu"},
	{"pathfinder_geometry", "MIT/Apache-2.0", "pathfinder.txt", "github.com/servo/pathfinder, at the commit of pathfinder_simd, because its own is gone"},
	{"pathfinder_simd", "MIT OR Apache-2.0", "pathfinder.txt", "github.com/servo/pathfinder"},
	{"profiling", "MIT OR Apache-2.0", "profiling.txt", "github.com/aclysma/profiling"},
	{"pulp-wasm-simd-flag", "MIT", "pulp.txt", "github.com/sarah-quinones/pulp"},
	{"rten rten-base rten-gemm rten-onnx rten-parallel rten-shape-inference rten-simd rten-tensor rten-vecmath", "MIT OR Apache-2.0", beside, "github.com/robertknight/rten"},
	{"seahash", "MIT", "seahash.txt", "gitlab.redox-os.org/redox-os/seahash"},
	{"sonora-aec3", "BSD-3-Clause", beside, "github.com/dignifiedquire/sonora"},
	{"spirv", "Apache-2.0", "spirv.txt", "github.com/gfx-rs/rspirv"},
	{"stacksafe", "Apache-2.0", "stacksafe.txt", "github.com/fast/stacksafe"},
	{"svg_fmt", "MIT/Apache-2.0", "svg_fmt.txt", "github.com/nical/rust_debug"},
	{"taffy", "MIT", "taffy.txt", "github.com/DioxusLabs/taffy"},
	{"xim-ctext xim-parser", "MIT", "xim.txt", "github.com/Riey/xim-rs"},
	{"zune-inflate", "MIT OR Apache-2.0 OR Zlib", "zune.txt", "github.com/etemesi254/zune-image"},
}

func keeps(crate string) (kept, bool) {
	for _, k := range keep {
		if slices.Contains(strings.Fields(k.crates), crate) {
			if !strings.Contains(k.file, "/") {
				k.file = "cmd/licenses/kept/" + k.file
			}
			return k, true
		}
	}
	return kept{}, false
}

// naming is how notices in Go files name a license without its text.
type naming struct{ name, version, id, file string } // version is as the notice says it

var named = []naming{ // the texts are from glibc 2.31 and GCC 10.2, whose headers these are
	{"GNU Lesser General Public License", "version 2.1 of the License, or (at your option) any later version", "LGPL-2.1-or-later", "lgpl-2.1.txt"},
	{"GNU General Public License", "version 3, or (at your option) any later version", "GPL-3.0-or-later", "gpl-3.txt"},
	{"GPL", "GPL version 3", "GPL-3.0-or-later", "gpl-3.txt"},
	{"Runtime Library Exception", "GCC Runtime Library Exception, version 3.1", "GCC-exception-3.1", "gcc-exception-3.1.txt"},
}

// more is what a crate has in it with a license of its own, in files that are not called so. Of code it is the
// notice at its top.
var more = map[string][]string{
	"freetype-sys": {
		"freetype2/docs/FTL.TXT",
		"freetype2/src/bdf/README",
		"freetype2/src/pcf/README",
		"freetype2/src/gzip/zlib.h",
		"freetype2/src/autofit/ft-hb.c",
	},
}

// rusts are the parts of the standard library of Rust that the Rust project made, which its page is about. The
// last one is only in programs that are measured.
var rusts = []string{
	"alloc", "core", "panic_abort", "panic_unwind", "proc_macro", "rustc_std_workspace_alloc", "rustc_std_workspace_core",
	"rustc_std_workspace_std", "std", "std_detect", "sysroot", "test", "unwind", "profiler_builtins",
}

// work is an embedded file of others.
type work struct{ of, name, license, file string }

var works = []work{
	{"app/src/finished/smart-turn-v3.2-cpu.onnx", "Smart Turn v3.2, the model", "BSD-2-Clause", beside},
}

// ours are the embedded files that were made for Swarm, and these licenses.
var ours = []string{
	"app/src/finished/LICENSES.txt",
	"app/src/looks/*.png",
	"app/src/looks/*.txt",
	"app/src/page/beside.js",
	"app/src/video.html",
	"chrome/addresses.js",
	"chrome/asking.js",
	"chrome/background.js",
	"chrome/helper.js",
	"chrome/icon*.png",
	"chrome/loads.js",
	"chrome/make.js",
	"chrome/manifest.json",
	"chrome/page.js",
	"chrome/popup.html",
	"chrome/popup.js",
	"chrome/steps.js",
	"chrome/style.css",
	"chrome/threads.js",
	"chrome/window.html",
	"chrome/window.js",
	"docs/avatar.md",
	"internal/api/version.txt",
	"internal/prices/list.json",
}
