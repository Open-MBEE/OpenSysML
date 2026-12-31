#!/usr/bin/env bash
# Provision the optional PDF toolchain for `sysml -render-document -doc-form pdf`
# into build/doc-pdf/: WeasyPrint (the default engine), pandoc (an alternative
# engine, which also drives WeasyPrint), mermaid-cli (mmdc) for Mermaid diagram
# pre-rendering, Graphviz for DOT diagrams, the PlantUML jar for PlantUML
# diagrams, d2 for D2 diagrams, and KaTeX for formula typesetting. Prince is
# commercial and is not provisioned here; install it separately and select it
# with -pdf-engine prince. Asciidoctor.js, which parses `rep language "asciidoc"`
# prose bodies for every output form, is provisioned here too, since it is
# installed the same way as the node tools above.
# Java, which runs the PlantUML jar, is not provisioned either: it is taken from
# PATH, or from where OPENSYSML_JAVA points.
#
# None of these tools is needed to build, test, or render Markdown: PDF output
# alone drives them, as subprocesses. This script pins each version so a PDF
# artifact is reproducible against one toolchain.
#
# Needs: curl, python3 (with venv), node/npm, and for Graphviz dpkg-deb (or ar
# and tar). After it finishes, export the variables it prints so the sysml
# binary finds the pinned copies.
set -euo pipefail

PANDOC_VERSION="3.10.2"
PANDOC_SHA256_AMD64="c7edd535941c48be6a362081a748272837de81ae11777202d9c341d3d8261c9a"
PANDOC_SHA256_ARM64="1c4d69f2a092bd47cb180e58a4aab7b9637101ced928252458c7d41a7f7fa71d"
WEASYPRINT_VERSION="70.0"
# mermaid-cli, KaTeX and Asciidoctor.js are pinned by the package.json and lockfile under
# scripts/mermaid, scripts/katex and scripts/asciidoc, installed as they stand under build/doc-pdf.

# Graphviz publishes x86_64 Debian packages per Ubuntu release; the tarball for
# the host's release is unpacked (not installed) under build/doc-pdf/graphviz.
GRAPHVIZ_VERSION="16.1.0"
GRAPHVIZ_SHA256_UBUNTU_22_04="35e749e7f87882a4ea2d99c260e7e5cefa77bc5c69a04d9a4873295784b6d14e"
GRAPHVIZ_SHA256_UBUNTU_24_04="1ac34dac4dde843ec0069d51c4a5e06f036dbf9a4303f4aaf157e0c8e03e4def"
GRAPHVIZ_SHA256_UBUNTU_26_04="f183e9e351576ab323ded649074cfef7945b7de223c7e43c42fb6ec2d3e32a7f"
PLANTUML_VERSION="1.2026.8"
PLANTUML_SHA256="5e1ecfa8ecd32c90b03bbf3b1eb6f020943f98ab0fcf4032be31a0002ee2c462"
# D2 publishes a static Linux binary per architecture, unpacked under build/doc-pdf/d2.
D2_VERSION="0.9.0"
D2_SHA256_AMD64="5669ddc46b99e942cc96078f4a4e36d5e62103348f4c05179ede27802fdd87a9"
D2_SHA256_ARM64="ac2c028697199479acb321db1e3d68caee9f2ba492ed73caa3cd13f3829bf913"

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dest="$repo_root/build/doc-pdf"
mkdir -p "$dest"

case "$(uname -m)" in
x86_64) pandoc_arch="amd64" pandoc_sha256="$PANDOC_SHA256_AMD64" d2_sha256="$D2_SHA256_AMD64" ;;
aarch64 | arm64) pandoc_arch="arm64" pandoc_sha256="$PANDOC_SHA256_ARM64" d2_sha256="$D2_SHA256_ARM64" ;;
*)
	echo "unsupported architecture $(uname -m); install pandoc yourself and point OPENSYSML_PANDOC at it" >&2
	exit 1
	;;
esac
if [[ "$(uname -s)" != "Linux" ]]; then
	echo "this script provisions Linux binaries; install the tools yourself on $(uname -s)" >&2
	exit 1
fi

pandoc_dir="$dest/pandoc-$PANDOC_VERSION"
if [[ -x "$pandoc_dir/bin/pandoc" ]]; then
	echo "pandoc $PANDOC_VERSION already present at $pandoc_dir"
else
	tarball="$dest/pandoc-$PANDOC_VERSION-linux-$pandoc_arch.tar.gz"
	echo "Fetching pandoc $PANDOC_VERSION ($pandoc_arch) ..."
	"$repo_root/scripts/fetch-https.sh" \
		"https://github.com/jgm/pandoc/releases/download/$PANDOC_VERSION/pandoc-$PANDOC_VERSION-linux-$pandoc_arch.tar.gz" "$tarball"
	echo "$pandoc_sha256  $tarball" | sha256sum -c -
	tar -xzf "$tarball" -C "$dest"
	rm -f "$tarball"
fi

venv="$dest/weasyprint"
if [[ -x "$venv/bin/weasyprint" ]]; then
	echo "WeasyPrint already present at $venv"
else
	echo "Installing WeasyPrint $WEASYPRINT_VERSION into a virtual environment ..."
	python3 -m venv "$venv"
	"$venv/bin/python" "$repo_root/scripts/pip-locked.py" "weasyprint==$WEASYPRINT_VERSION" >"$dest/weasyprint.txt"
	"$venv/bin/python" -m pip install --quiet --require-hashes --only-binary :all: --requirement "$dest/weasyprint.txt"
fi

# locked <name>: build/doc-pdf/<name> was installed from the lockfile scripts/<name> commits.
locked() {
	local name=$1
	cmp -s "$repo_root/scripts/$name/package.json" "$dest/$name/package.json" &&
		cmp -s "$repo_root/scripts/$name/package-lock.json" "$dest/$name/package-lock.json"
}

# install_locked <name>: installs exactly the packages the lockfile names, each against its digest.
# No dependency's lifecycle script runs.
install_locked() {
	local name=$1
	mkdir -p "$dest/$name"
	cp "$repo_root/scripts/$name/package.json" "$repo_root/scripts/$name/package-lock.json" "$dest/$name/"
	(cd "$dest/$name" && npm ci --silent --no-fund --no-audit --ignore-scripts)
}

mermaid="$dest/mermaid"
# puppeteer.json is written last, so it is what says the install finished: mmdc
# exists before the browser it launches has been downloaded.
if [[ -x "$mermaid/node_modules/.bin/mmdc" && -s "$mermaid/puppeteer.json" ]] && locked mermaid; then
	echo "mermaid-cli already present at $mermaid"
else
	echo "Installing mermaid-cli (scripts/mermaid/package-lock.json) ..."
	rm -f "$mermaid/puppeteer.json"
	install_locked mermaid
	# The installer answers "chrome@<version> <path to the executable>"; the path
	# is the rest of the line, spaces and all.
	installed="$(PUPPETEER_CACHE_DIR="$mermaid/browsers" \
		"$mermaid/node_modules/.bin/puppeteer" browsers install chrome)"
	chrome="${installed#* }"
	if [[ ! -x "$chrome" ]]; then
		echo "puppeteer installed no executable browser: $installed" >&2
		exit 1
	fi
	# That browser is outside puppeteer's default cache, so name it here.
	# Sandboxing needs user namespaces, which containers often lack.
	CHROME="$chrome" python3 - >"$mermaid/puppeteer.json" <<'PY'
import json, os

# A browser call gets five minutes, not three: a loaded machine starts slowly.
print(json.dumps({"executablePath": os.environ["CHROME"],
                  "args": ["--no-sandbox", "--disable-setuid-sandbox"],
                  "protocolTimeout": 300000}))
PY
fi

katex="$dest/katex"
if [[ -x "$katex/node_modules/.bin/katex" && -s "$katex/node_modules/katex/dist/katex.min.css" ]] && locked katex; then
	echo "KaTeX already present at $katex"
else
	echo "Installing KaTeX (scripts/katex/package-lock.json) ..."
	install_locked katex
fi

asciidoctor="$dest/asciidoctor"
asciidoctor_src="$repo_root/scripts/asciidoc"
if [[ -x "$asciidoctor/asciidoctor-json.js" && -d "$asciidoctor/node_modules/@asciidoctor/core" ]] &&
	cmp -s "$asciidoctor_src/package.json" "$asciidoctor/package.json" &&
	cmp -s "$asciidoctor_src/package-lock.json" "$asciidoctor/package-lock.json" &&
	cmp -s "$asciidoctor_src/asciidoctor-json.js" "$asciidoctor/asciidoctor-json.js"; then
	echo "Asciidoctor.js already present at $asciidoctor"
else
	echo "Installing Asciidoctor.js (scripts/asciidoc/package-lock.json) ..."
	mkdir -p "$asciidoctor"
	cp "$asciidoctor_src/package.json" "$asciidoctor_src/package-lock.json" \
		"$asciidoctor_src/asciidoctor-json.js" "$asciidoctor/"
	chmod +x "$asciidoctor/asciidoctor-json.js"
	(cd "$asciidoctor" && npm ci --silent --no-fund --no-audit --ignore-scripts)
	if ! printf 'ok\n' | "$asciidoctor/asciidoctor-json.js" | grep -q '"paragraph"'; then
		echo "the installed Asciidoctor.js converter does not run" >&2
		exit 1
	fi
fi

graphviz="$dest/graphviz"
# Graphviz is x86_64 only here; elsewhere the package manager's dot serves,
# pointed at by OPENSYSML_DOT.
graphviz_note=""
if [[ -x "$graphviz/bin/dot" ]]; then
	echo "Graphviz $GRAPHVIZ_VERSION already present at $graphviz"
elif [[ "$pandoc_arch" != "amd64" ]]; then
	graphviz_note="Graphviz is not published for $(uname -m); install it with the package manager and point OPENSYSML_DOT at its dot."
else
	ubuntu_version="$(. /etc/os-release 2>/dev/null && [[ "${ID:-}" == "ubuntu" ]] && echo "${VERSION_ID:-}" || true)"
	case "$ubuntu_version" in
	22.04) graphviz_sha256="$GRAPHVIZ_SHA256_UBUNTU_22_04" ;;
	24.04) graphviz_sha256="$GRAPHVIZ_SHA256_UBUNTU_24_04" ;;
	26.04) graphviz_sha256="$GRAPHVIZ_SHA256_UBUNTU_26_04" ;;
	*) graphviz_sha256="" ;;
	esac
	if [[ -z "$graphviz_sha256" ]]; then
		graphviz_note="Graphviz is published for Ubuntu 22.04, 24.04 and 26.04 only; install it with the package manager and point OPENSYSML_DOT at its dot."
	else
		echo "Fetching Graphviz $GRAPHVIZ_VERSION (Ubuntu $ubuntu_version) ..."
		tarball="$dest/graphviz-$GRAPHVIZ_VERSION-debs.tar.xz"
		"$repo_root/scripts/fetch-https.sh" \
			"https://gitlab.com/api/v4/projects/4207231/packages/generic/graphviz-releases/$GRAPHVIZ_VERSION/ubuntu_${ubuntu_version}_graphviz-$GRAPHVIZ_VERSION-debs.tar.xz" "$tarball"
		echo "$graphviz_sha256  $tarball" | sha256sum -c -
		debs="$dest/graphviz-debs"
		rm -rf "$debs" "$graphviz"
		mkdir -p "$debs" "$graphviz/root" "$graphviz/bin"
		# Only the executables and their libraries; the language bindings,
		# headers and documentation stay packed.
		tar -xJf "$tarball" -C "$debs" "graphviz_${GRAPHVIZ_VERSION}-1_amd64.deb" "libgraphviz4_${GRAPHVIZ_VERSION}-1_amd64.deb"
		for deb in "$debs/graphviz_${GRAPHVIZ_VERSION}-1_amd64.deb" "$debs/libgraphviz4_${GRAPHVIZ_VERSION}-1_amd64.deb"; do
			if command -v dpkg-deb >/dev/null 2>&1; then
				dpkg-deb -x "$deb" "$graphviz/root"
			else
				(cd "$debs" && ar x "$deb" data.tar.xz && tar -xJf data.tar.xz -C "$graphviz/root" && rm -f data.tar.xz)
			fi
		done
		rm -rf "$debs" "$tarball"
		# The packages expect /usr; a wrapper points the unpacked copy at its
		# own libraries and plugins instead.
		cat >"$graphviz/bin/dot" <<'SH'
#!/usr/bin/env bash
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../root" && pwd)"
export LD_LIBRARY_PATH="$root/usr/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
export GVBINDIR="$root/usr/lib/graphviz"
exec "$root/usr/bin/dot" "$@"
SH
		chmod 0755 "$graphviz/bin/dot"
		# The renderers that need libraries the package does not carry (DevIL,
		# Ghostscript, LASi, Poppler) are dropped, then the plugin table the
		# package's install step would have written is written here.
		rm -f "$graphviz"/root/usr/lib/graphviz/libgvplugin_{devil,gs,lasi,poppler}.so*
		"$graphviz/bin/dot" -c
		if ! "$graphviz/bin/dot" -V 2>&1 | grep -q "graphviz version $GRAPHVIZ_VERSION"; then
			echo "the unpacked Graphviz does not run: $("$graphviz/bin/dot" -V 2>&1)" >&2
			exit 1
		fi
		# The dot and neato layouts are what the PDF backend runs; neato's plugin
		# links against the host's GTS (libgts-0.7-5), which apt installs.
		for engine in dot neato; do
			if ! echo 'digraph { a -> b }' | "$graphviz/bin/dot" "-K$engine" -Tsvg >/dev/null 2>"$dest/graphviz-$engine.err"; then
				echo "the unpacked Graphviz has no $engine layout: $(cat "$dest/graphviz-$engine.err")" >&2
				echo "install its missing library (neato needs libgts-0.7-5) and run this script again" >&2
				rm -rf "$graphviz"
				exit 1
			fi
			rm -f "$dest/graphviz-$engine.err"
		done
	fi
fi

plantuml="$dest/plantuml/plantuml-$PLANTUML_VERSION.jar"
if [[ -s "$plantuml" ]]; then
	echo "PlantUML $PLANTUML_VERSION already present at $plantuml"
else
	echo "Fetching PlantUML $PLANTUML_VERSION ..."
	mkdir -p "$(dirname "$plantuml")"
	"$repo_root/scripts/fetch-https.sh" \
		"https://github.com/plantuml/plantuml/releases/download/v$PLANTUML_VERSION/plantuml-$PLANTUML_VERSION.jar" "$plantuml.part"
	echo "$PLANTUML_SHA256  $plantuml.part" | sha256sum -c -
	mv "$plantuml.part" "$plantuml"
fi

d2="$dest/d2/d2-v$D2_VERSION/bin/d2"
if [[ -x "$d2" ]]; then
	echo "D2 $D2_VERSION already present at $d2"
else
	echo "Fetching D2 $D2_VERSION ..."
	mkdir -p "$dest/d2"
	tarball="$dest/d2-v$D2_VERSION-linux-$pandoc_arch.tar.gz"
	"$repo_root/scripts/fetch-https.sh" \
		"https://github.com/terrastruct/d2/releases/download/v$D2_VERSION/d2-v$D2_VERSION-linux-$pandoc_arch.tar.gz" "$tarball"
	echo "$d2_sha256  $tarball" | sha256sum -c -
	rm -rf "$dest/d2/d2-v$D2_VERSION"
	tar -xzf "$tarball" -C "$dest/d2" "d2-v$D2_VERSION/bin/d2"
	rm -f "$tarball"
	if ! d2_version="$("$d2" --version 2>&1)" || ! grep -q "^v$D2_VERSION$" <<<"$d2_version"; then
		echo "the unpacked D2 does not run: $d2_version" >&2
		exit 1
	fi
fi

echo
echo "Done. Point the sysml binary at the pinned copies:"
echo "  export OPENSYSML_PANDOC=$pandoc_dir/bin/pandoc"
echo "  export OPENSYSML_WEASYPRINT=$venv/bin/weasyprint"
echo "  export OPENSYSML_MMDC=$mermaid/node_modules/.bin/mmdc"
echo "  export OPENSYSML_MMDC_PUPPETEER=$mermaid/puppeteer.json"
echo "  export OPENSYSML_KATEX=$katex/node_modules/.bin/katex"
echo "  export OPENSYSML_ASCIIDOCTOR=$asciidoctor/asciidoctor-json.js"
if [[ -n "$graphviz_note" ]]; then
	echo "  # $graphviz_note"
else
	echo "  export OPENSYSML_DOT=$graphviz/bin/dot"
fi
echo "  export OPENSYSML_PLANTUML_JAR=$plantuml"
echo "  export OPENSYSML_D2=$d2"
if command -v java >/dev/null 2>&1; then
	echo "  # java is on PATH ($(command -v java)); set OPENSYSML_JAVA to use another."
else
	echo "  # java is not on PATH: install a JRE and point OPENSYSML_JAVA at it to draw PlantUML diagrams."
fi
