package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/guard/flags"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/catalog"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/usage"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/reference"
)

const mcpCommand = "sysml-mcp"

// options is what the command line resolves to.
type options struct {
	root            string
	tools           string
	strict          bool
	noRecordCache   bool
	cacheSize       int
	userLibraryPath string
	logLevel        string
	http            string
	allowOrigin     string
	auth            *flags.Options
	publicURL       string
	stdio           bool
	tlsCert         string
	tlsKey          string
	// shutdownTimeout and maxBodyBytes bound the HTTP transport's stop and
	// its requests.
	shutdownTimeout time.Duration
	maxBodyBytes    int64
	mintAPIKey      bool
	subject         string
	scopes          string
	expires         time.Duration
	revokeAPIKey    string
	showVersion     bool
	showHelp        bool
	showMan         bool
	printConfig     hostFlag
	configCommand   string
	configNpx       bool
	// given names the flags set on the command line or from the environment,
	// for the checks that ask whether a flag was used rather than what it holds.
	given map[string]bool
}

// envPrefix starts the environment variable each flag is read from when the
// command line leaves it unset: OPENSYSML_MCP_LOG_LEVEL for -log-level.
const envPrefix = "OPENSYSML_MCP_"

// registerFlags declares the server's flags on fs, so a run, the help and the
// man page all read one declaration of each. -h/-help are flags rather than the
// flag package's own so that help asked for is a result on stdout, and -stdio
// names the default transport: agent hosts pass it, so it is accepted and
// documented rather than rejected.
func registerFlags(fs *flag.FlagSet) *options {
	var o options
	fs.StringVar(&o.root, "root", ".",
		"Workspace folder whose model documents the server indexes and edits; default the current directory, which an agent host sets to the project")
	fs.StringVar(&o.tools, "tools", "all",
		"Tool groups to serve, comma-separated: lsp (diagnostics, navigation, editing, rendering), runtime (one-shot evaluation, execution, verification, conversion), session (persistent REPL sessions); default all")
	fs.BoolVar(&o.strict, "strict", false,
		"Serve strict conformance from the start: notation no pinned SysML v2 production admits is an error")
	fs.BoolVar(&o.noRecordCache, "no-record-cache", false,
		"Parse every document and hold it loaded, and analyze every model the runtime tools parse, reading no interface or model record from the record cache and writing none; default off, or OPENSYSML_RECORD_CACHE=0")
	fs.StringVar(&o.userLibraryPath, "user-library-path", os.Getenv("OPENSYSML_USER_LIBRARY_PATH"),
		"Directory of shared SysML and KerML definitions for all runtime clients (or OPENSYSML_USER_LIBRARY_PATH)")
	fs.IntVar(&o.cacheSize, "cache-size", 100, "Maximum number of parsed models the runtime tools hold; at least 1")
	fs.StringVar(&o.logLevel, "log-level", "warn", "Lowest level logged to stderr: debug, info, warn or error")
	fs.BoolVar(&o.stdio, "stdio", false, "Serve over stdin/stdout (the default transport; accepted for hosts that name it; not with -http)")
	fs.StringVar(&o.http, "http", "",
		"Serve over Streamable HTTP at the path /mcp of this address instead of stdin/stdout, as host:port or a port alone, which binds loopback; "+
			"every client shares the one workspace, runtime cache and set of REPL sessions. An address other machines reach is served only with a credential: a bearer token (-token-file, -token or "+mcp.TokenEnv+"), API keys (-api-keys) or both")
	fs.StringVar(&o.allowOrigin, "allow-origin", "",
		"Origins, comma-separated as scheme://host[:port], granted cross-origin access to the HTTP transport (the CORS headers and preflight answer a browser needs); "+
			"loopback origins and requests with no Origin header are admitted without a grant, any other origin is refused")
	o.auth = flags.Register(fs, mcp.TokenEnv)
	fs.StringVar(&o.publicURL, "public-url", "",
		"URL clients reach the HTTP transport at when a proxy in front terminates TLS or rewrites the path, as https://models.example.org/mcp (a plain path, no query); "+
			"named as the protected resource and in the bearer challenge, and by the -print-config block; default each request's own scheme and Host")
	fs.StringVar(&o.tlsCert, "tls-cert", "", "TLS certificate file for the HTTP transport; with -tls-key, the transport serves https")
	fs.StringVar(&o.tlsKey, "tls-key", "", "TLS private key file for the HTTP transport")
	fs.DurationVar(&o.shutdownTimeout, "shutdown-timeout", mcp.DefaultShutdownTimeout,
		"How long a stopping HTTP server waits for its connections to drain after closing the sessions, as a Go duration; default 30s")
	fs.Int64Var(&o.maxBodyBytes, "max-body-bytes", mcp.DefaultMaxBodyBytes,
		"Largest request body, in bytes, the HTTP transport reads at /mcp; a larger one is refused with 413. Default 4194304 (4 MiB)")
	fs.BoolVar(&o.mintAPIKey, "mint-api-key", false,
		"Mint an API key osk_<id>.<secret> for -subject with -scopes, print it once to stdout, append its record to the -api-keys file (created when absent) and exit")
	fs.StringVar(&o.subject, "subject", "", "Who the key minted with -mint-api-key speaks for: a user name, an e-mail address, a CI job")
	fs.StringVar(&o.scopes, "scopes", "", "Scopes the key minted with -mint-api-key grants, comma-separated (RFC 6749 scope tokens)")
	fs.DurationVar(&o.expires, "expires", 0, "Lifetime of the key minted with -mint-api-key, as 720h or 90m; none by default, a key that does not expire")
	fs.StringVar(&o.revokeAPIKey, "revoke-api-key", "", "Mark the key of this id disabled in the -api-keys file and exit")
	fs.Var(&o.printConfig, "print-config",
		"Write the configuration block declaring this server to an agent host — "+strings.Join(hostNames(), ", ")+" — to stdout and exit; alone, list the hosts")
	fs.StringVar(&o.configCommand, "print-config-command", "",
		"Command the -print-config block names instead of this binary's absolute path, such as sysml-mcp when it is on PATH")
	fs.BoolVar(&o.configNpx, "print-config-npx", false,
		"Make the -print-config block start the server as npx -y "+npmPackage+", which npm installs on first use, instead of naming this binary")
	fs.BoolVar(&o.showVersion, "version", false, "Show version information")
	fs.BoolVar(&o.showVersion, "v", false, "Show version (shorthand)")
	fs.BoolVar(&o.showHelp, "help", false, "Show this help and exit")
	fs.BoolVar(&o.showHelp, "h", false, "Show this help (shorthand)")
	fs.BoolVar(&o.showMan, "man", false, "Write this command's manual page, in roff, to stdout and exit")
	return &o
}

// docFlags is a flag set holding the server's flags, for rendering the help or
// the man page without a command line to parse.
func docFlags() *flag.FlagSet {
	fs := flag.NewFlagSet(mcpCommand, flag.ContinueOnError)
	registerFlags(fs)
	return fs
}

// hostList names the hosts -print-config knows, each with the file it reads.
func hostList() string {
	parts := make([]string, len(hosts))
	for i, h := range hosts {
		parts[i] = h.name + " (" + h.file + ")"
	}
	return strings.Join(parts, ", ")
}

// doc describes the server for both the terminal help and the man page, so a
// setting documented for one is documented for the other.
func doc() usage.Doc {
	return usage.Doc{
		Command:    mcpCommand,
		ManSection: 1,
		Summary:    "Model Context Protocol server for SysML v2 and KerML",
		Synopsis:   []string{"[options]", "-http ADDR [options]"},
		Description: []string{
			"sysml-mcp serves OpenSysML to coding agents over the Model Context " +
				"Protocol, as tools an agent calls: the language server's " +
				"diagnostics, navigation, editing and rendering over the model " +
				"documents under the workspace root; the runtime's one-shot " +
				"parsing, evaluation, instantiation, execution, verification, " +
				"querying and conversion; and named REPL sessions whose " +
				"declarations, instances and runs persist across calls; " +
				protocolMessage + ".",
			"The documents under the root are managed as one workspace, so a " +
				"declaration in one resolves against the others, and the standard " +
				"library is the copy embedded in this binary unless " +
				"OPENSYSML_LIBRARY_PATH names another.",
		},
		Sections: []usage.Section{{
			Title: "Starting the server",
			Examples: []usage.Example{
				usage.Ex(mcpCommand, "What an agent host runs, in the project directory"),
				usage.Ex("sysml-mcp -root models", "Serve the models under another folder"),
				usage.Ex("sysml-mcp -tools lsp,runtime", "Serve without persistent sessions"),
			},
			Paragraphs: []string{
				"An agent host declares the server in its configuration, as " +
					"{\"mcp\": {\"sysml\": {\"type\": \"local\", \"command\": [\"sysml-mcp\"]}}} " +
					"in OpenCode's opencode.json, and starts it with the project as the " +
					"working directory.",
			},
		}, {
			Title: "Transports",
			Lead: []string{
				"Without -http the protocol is spoken over stdin and stdout: the host " +
					"starts the server, which serves that one client and exits when " +
					"the stream closes. With -http the server is started once and " +
					"serves every client that connects to its address over the " +
					"Streamable HTTP transport, at the path /mcp, until it is told to " +
					"stop with SIGINT or SIGTERM; stopping closes the sessions and " +
					"waits up to -shutdown-timeout (30 seconds) for the connections to " +
					"drain. The clients share one workspace and one runtime cache; " +
					"REPL sessions belong to the principal that opened them (see " +
					"Scopes), so a session_* name opened by one client is the session " +
					"every other client of the same principal sees under that name, " +
					"and no other principal does.",
			},
			Examples: []usage.Example{
				usage.Ex("sysml-mcp -http 8765", "Serve http://localhost:8765/mcp to this machine"),
				usage.Ex("sysml-mcp -http 0.0.0.0:8765 -token-file mcp.token -tls-cert server.crt -tls-key server.key", "Serve every interface over https to clients that hold the token"),
				usage.Ex("sysml-mcp -http 0.0.0.0:8765 -token-file mcp.token -allow-origin https://agents.example.org", "Answer one browser origin besides loopback"),
				usage.Ex("sysml-mcp -http 8765 -token-file mcp.token -public-url https://models.example.org/mcp", "Serve loopback behind a proxy that terminates TLS at that URL"),
				usage.Ex("sysml-mcp -http 0.0.0.0:8765 -public-url https://models.example.org/mcp -oidc-issuer https://sso.example.org/realms/models -tls-cert server.crt -tls-key server.key", "Serve clients that sign on at that provider"),
			},
			Paragraphs: []string{
				"An address with no host, or a port alone, binds loopback, which only " +
					"this machine reaches, and is served as it is. Any other address is " +
					"served only with a bearer token, named by -token-file, -token or " +
					mcp.TokenEnv + ": the server is an OAuth 2.1 resource server in the " +
					"minimal form, with one token issued by whoever runs it, so every " +
					"request must carry Authorization: Bearer TOKEN, and one that does " +
					"not is refused with 401 and a WWW-Authenticate challenge naming the " +
					"resource metadata at /.well-known/oauth-protected-resource/mcp, " +
					"both naming the endpoint as the request reached it, or as " +
					"-public-url says when a proxy in front terminates TLS. " +
					"Starting on such an address with no token is refused. A token given " +
					"for a loopback address is enforced the same way. The token is " +
					"letters, digits and -._~+/ (RFC 6750), is never logged, and is best " +
					"generated, as by openssl rand -base64 32, and kept in a file only " +
					"the server's user reads. -tls-cert and -tls-key, both given, serve " +
					"https, which a token sent over a network needs; one without the " +
					"other is refused.",
				"A request is answered when its Origin header is absent, names a " +
					"loopback origin (localhost, 127.0.0.0/8 or ::1 over any scheme " +
					"and port) or names an origin listed in -allow-origin exactly; any " +
					"other origin is refused with 403, which keeps a page on another " +
					"site from reaching the server through a DNS name rebound to this " +
					"machine. The wildcard origin is not accepted. A request whose " +
					"MCP-Protocol-Version header names a version the server does not " +
					"speak is refused with 400.",
				"-oidc-issuer URL has the server accept the access tokens an OpenID " +
					"provider issues, beside the token above or in its place: the " +
					"provider's discovery document is read when the first token arrives, " +
					"its signing keys when a token needs them, and a token is accepted " +
					"when its signature verifies and its iss is the issuer, its aud names " +
					"this endpoint (-public-url, or -oidc-audience when the provider puts " +
					"another value there), and its exp and nbf admit the moment, 30 " +
					"seconds of clock skew allowed. The caller is the token's sub, named " +
					"by preferred_username, email or name, with the scopes of its scope " +
					"or scp claim, or of the claim -oidc-scope-claim names. An expired " +
					"token is refused with 401 and error=\"invalid_token\", a token the " +
					"provider cannot be reached to verify with 503, and the resource " +
					"metadata names the issuer under authorization_servers and the " +
					"tools' scopes under scopes_supported, which is how a host finds the " +
					"provider from the challenge and asks it for a token. A provider " +
					"whose tokens are not JWTs is asked about them at -oidc-introspect " +
					"URL (RFC 7662) as the client -oidc-client-file holds, a JSON file " +
					"with client_id and client_secret; without it, a bearer token that " +
					"is not a JWT is checked against the token above.",
			},
		}, scopesSection(), {
			Title: "Running as a service",
			Lead: []string{
				"With -http the server also answers two open endpoints on the same " +
					"address, outside the origin check and the token, for the probes " +
					"a deployment makes: GET /health answers 200 as soon as the address " +
					"is bound, naming the service and its version, and says the process " +
					"is alive; GET /ready answers 503 while the workspace is being " +
					"indexed and the runtime's standard library prepared, 200 once a " +
					"client's first call would be answered in full, and 503 again while " +
					"a stopping server drains. A protocol request arriving before the " +
					"server is ready is answered 503 with Retry-After rather than served " +
					"partially. A request body over -max-body-bytes is refused with 413.",
				"Every flag is also read from the environment, for a unit file or a " +
					"container that cannot edit a command line: the variable " + envPrefix +
					"<FLAG> holds the flag's value, with the flag's name in upper case and " +
					"each dash an underscore, as " + usage.EnvName(envPrefix, "log-level") +
					" for -log-level and " + usage.EnvName(envPrefix, "http") + " for -http. " +
					"A flag on the command line wins over its variable, a variable set to " +
					"nothing is as good as unset, and a value the flag would refuse is " +
					"refused the same way, with exit status 2. " + mcp.TokenEnv + " is the " +
					"variable of -token, read as it always was, and " +
					usage.EnvName(envPrefix, "token-file") + " that of -token-file, each " +
					"consulted only when neither token flag is given.",
			},
			Examples: []usage.Example{
				usage.Ex("curl -s http://localhost:8765/health", "Ask whether the process is alive"),
				usage.Ex("curl -s -o /dev/null -w '%{http_code}' http://localhost:8765/ready", "200 once the server is ready for its first call"),
				usage.Ex(usage.EnvName(envPrefix, "http")+"=0.0.0.0:8765 "+usage.EnvName(envPrefix, "token-file")+"=/run/secrets/mcp.token sysml-mcp", "Configure the transport from the environment"),
			},
		}, {
			Title: "Configuring a host",
			Lead: []string{
				"-print-config writes the block a host reads, naming this binary by " +
					"its absolute path so the host finds it wherever it was installed; " +
					"-print-config-command names another command instead, such as " +
					"sysml-mcp when it is on PATH, and -print-config-npx names " +
					"npx -y " + npmPackage + ", which installs the release binary for the " +
					"host's platform from npm on first use, so a machine with Node needs " +
					"nothing else. With -http (and -tls-cert for https) the block names " +
					"the URL of a server already serving that address instead, and with " +
					"its token (-token-file, -token or " + mcp.TokenEnv + ") the " +
					"Authorization header the host sends, written in clear, so such a " +
					"block belongs in a file the host reads privately, not in version " +
					"control; every host reads the URL form. The hosts, with the file " +
					"each reads, are " + hostList() + ".",
			},
			Examples: []usage.Example{
				usage.Ex("sysml-mcp -print-config", "List the hosts"),
				usage.Ex("sysml-mcp -print-config opencode", "The mcp block of opencode.json"),
				usage.Ex("sysml-mcp -print-config codex >> ~/.codex/config.toml", "Append the [mcp_servers.sysml] table"),
				usage.Ex("sysml-mcp -print-config cursor -print-config-command sysml-mcp", "A block that finds the server on PATH"),
				usage.Ex("sysml-mcp -print-config vscode -print-config-npx", "A block that runs the server from npm"),
				usage.Ex("sysml-mcp -print-config vscode -http 8765", "A block reaching http://localhost:8765/mcp"),
				usage.Ex("sysml-mcp -print-config cursor -http models.example.org:8443 -tls-cert server.crt -tls-key server.key -token-file mcp.token", "A block reaching a remote server with its token"),
			},
		}, toolsSection(), {
			Title: "Exit status",
			Lead:  []string{"The status reports how the session ended:"},
			Items: []usage.Item{
				usage.Entry("0", "The protocol was served to its end: the client closed the stream, or the process was told to stop."),
				usage.Entry("1", "The server could not start, as when the -http address is in use, or the session ended in a protocol error."),
				usage.Entry("2", "The command line could not be acted on."),
			},
		}, {
			Title:   "Environment",
			ManOnly: true,
			Lead: []string{
				"Each flag above is read from " + envPrefix + "<FLAG> when the command " +
					"line leaves it unset, as the Running as a service section says. " +
					"The run bounds every binary reads are:",
			},
			Items: append(usage.BudgetEnvironment(), usage.Item{
				Label: reference.RemoteEnvVar,
				Text:  "Set to 1 or true to let the reference_lookup and reference_search tools answer about a SysML v2 / KerML release other than the bundled one, downloading it by its tag from the pilot implementation repository on GitHub and caching it under the user cache directory. Unset, the tools use no network.",
			}),
			Paragraphs: []string{usage.LegacyPrefixNote, usage.BudgetScopeNote},
		}, {
			Title:   "Reporting bugs",
			ManOnly: true,
			Paragraphs: []string{
				"Report bugs at https://github.com/Open-MBEE/OpenSysML/issues.",
			},
		}},
		SeeAlso: []string{"sysml(1)", "sysml-lsp(1)", "sysml-grpc(1)", "https://github.com/Open-MBEE/OpenSysML"},
	}
}

// scopesSection names the scopes a caller needs, from the catalog that also
// assigns them to the tools, so the manual page cannot drift from the server.
func scopesSection() usage.Section {
	sec := usage.Section{
		Title: "Scopes",
		Lead: []string{
			"Every tool requires one scope (RFC 6749 § 3.3), named in the Tools " +
				"section and by tool_catalog, and a tools/call by a principal whose " +
				"credential lacks it is refused with an error naming the scope; " +
				"tools/list is not narrowed; repl_command is admitted with sysml:read " +
				"and then requires, for the % command given, the scope of the typed " +
				"tool doing the same. Over stdin and stdout, and over -http " +
				"without a token, the one local caller holds every scope. The bearer " +
				"token named by -token-file, -token or " + mcp.TokenEnv + " holds " +
				"every scope. Each call is recorded on the log (-log-level info) with " +
				"the principal, its source, the remote address, the tool, its scope, " +
				"the outcome and the duration, and never the credential or the " +
				"arguments.",
		},
	}
	for _, s := range catalog.Scopes() {
		sec.Items = append(sec.Items, usage.Entry(string(s), scopeMeaning[s]))
	}
	return sec
}

// scopeMeaning is what the manual page says each scope grants.
var scopeMeaning = map[catalog.Scope]string{
	catalog.ScopeRead:    "Ask about the workspace and the model: queries, diagnostics, hover, conversions and edits answered as text, nothing another caller sees changed.",
	catalog.ScopeWrite:   "Write the workspace: files replaced with apply, documents held open or released, prompt commands that may save.",
	catalog.ScopeExecute: "Execute the model: actions, state machines, analyses, solving, debugging and REPL evaluation in a session.",
	catalog.ScopeSession: "Open, load, list, clear and close the caller's own REPL sessions; session names are private to the principal.",
	catalog.ScopeAdmin:   "See and close every principal's sessions through session_list and session_close; no tool requires it.",
}

// toolsSection lists every tool the server can serve, from the catalog that
// also drives registration and the tool_catalog tool, so the manual page
// cannot drift from the tools (`make man` regenerates it, `make man-check`
// fails when it was not).
func toolsSection() usage.Section {
	sec := usage.Section{
		Title: "Tools",
		Lead: []string{
			"The tools, by the group that serves them (-tools), each with the " +
				"scope a caller needs (see Scopes) and the sysml-grpc RPC or sysml " +
				"flag it stands for. The tool_catalog tool answers this list to the " +
				"client, narrowed to the groups served.",
		},
	}
	for _, e := range catalog.Entries(catalog.Groups()...) {
		group := string(e.Group)
		if group == "" {
			group = "every group"
		}
		text := fmt.Sprintf("%s, %s: %s", group, e.Scope, e.Summary)
		if op := e.Operation(); op != "none" {
			text = fmt.Sprintf("%s, %s: %s (%s).", group, e.Scope, strings.TrimSuffix(e.Summary, "."), op)
		}
		sec.Items = append(sec.Items, usage.Entry(e.Name, text))
	}
	return sec
}
