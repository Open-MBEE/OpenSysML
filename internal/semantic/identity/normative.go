// The name-based UUIDs (RFC 4122 v5) KerML fixes for the named elements of the
// standard library, derived as the SysML v2 pilot does:
//
//	package    = uuid5(NAMESPACE_URL, prefix + escaped(package name))
//	descendant = uuid5(package, escaped qualified name)
//	membership = uuid5(package, escaped qualified name + "/owningMembership")

package identity

import (
	"crypto/sha1" // #nosec G505 -- RFC 4122 defines a version 5 UUID over SHA-1; it names, it does not protect
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Language is the half of the standard library an element belongs to, which
// picks the prefix its library package's id is minted under.
type Language uint8

const (
	// KerML is the Kernel libraries: Kernel Semantic, Data Type and Function.
	KerML Language = iota + 1
	// SysML is the Systems and Domain libraries.
	SysML
	// OpenSysML is this implementation's own extension libraries, whose ids it
	// fixes the same way under their upstream URL.
	OpenSysML
)

// ExtensionPrefix is the URL the OpenSysML extension-library package ids hash
// under: the libraries' upstream home, as the OMG libraries hash under their
// specification URL. Not the pilot's choice: loaded as a library directory, the
// pilot hashes any library under the SysML specification URL.
const ExtensionPrefix = "https://github.com/Open-MBEE/OpenSysML-Extensions-Library/"

// Prefix is the URL the language's library package ids hash under.
func (l Language) Prefix() string {
	switch l {
	case KerML:
		return "https://www.omg.org/spec/KerML/"
	case SysML:
		return "https://www.omg.org/spec/SysML/"
	case OpenSysML:
		return ExtensionPrefix
	}
	return ""
}

func (l Language) String() string {
	switch l {
	case KerML:
		return "KerML"
	case SysML:
		return "SysML"
	case OpenSysML:
		return "OpenSysML"
	}
	return "unknown"
}

// NamespaceURL is the RFC 4122 name space for URLs, the root of every library id.
var NamespaceURL = mustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8")

// NamespaceOID is the RFC 4122 name space for OIDs, under which the pilot and
// toolkit mint the ids of references that resolved to no library element.
var NamespaceOID = mustParse("6ba7b812-9dad-11d1-80b4-00c04fd430c8")

// UnresolvedElementID is the id an interchange document mints for a name that
// resolved to nothing: uuid5(NamespaceOID, "unresolved:"+qualifiedName).
func UnresolvedElementID(qualifiedName string) string {
	return uuid5(NamespaceOID, "unresolved:"+qualifiedName).String()
}

// NamespaceOf is the uuid5 id namespace minted under the URL name space for
// name — the root a document's uuid element ids derive under.
func NamespaceOf(name string) string {
	return uuid5(NamespaceURL, name).String()
}

// DerivedID is uuid5(namespace, name), namespace spelled as a uuid5-derived id.
func DerivedID(namespace, name string) string {
	return uuid5(mustParse(namespace), name).String()
}

// AnonymousMemberID is this implementation's id for an unnamed library member: uuid5 under
// its owner's id of metaclass and declaration ordinal; the pilot publishes no rule for these.
func AnonymousMemberID(ownerID, metaclass string, ordinal int) string {
	if ownerID == "" || metaclass == "" || ordinal < 0 {
		return ""
	}
	return uuid5(mustParse(ownerID), "/"+metaclass+"["+strconv.Itoa(ordinal)+"]").String()
}

// AnonymousMemberOwningMembershipID is the id of the OwningMembership owning the
// anonymous library member AnonymousMemberID names.
func AnonymousMemberOwningMembershipID(ownerID, metaclass string, ordinal int) string {
	if ownerID == "" || metaclass == "" || ordinal < 0 {
		return ""
	}
	return uuid5(mustParse(ownerID), "/"+metaclass+"["+strconv.Itoa(ordinal)+"]"+owningMembershipPath).String()
}

// AliasMembershipID is this implementation's id for the Membership of a library alias: uuid5 under
// its owner's id of metaclass and index among such memberships; the pilot publishes no rule for these.
func AliasMembershipID(ownerID, metaclass string, index int) string {
	if ownerID == "" || metaclass == "" || index < 0 {
		return ""
	}
	return uuid5(mustParse(ownerID), "/"+metaclass+"["+strconv.Itoa(index)+"]"+aliasMembershipPath).String()
}

// Separator joins the segments of a qualified name.
const Separator = "::"

// owningMembershipPath is the path suffix an owning membership's id hashes.
const owningMembershipPath = "/owningMembership"

// aliasMembershipPath is the path suffix an alias membership's id hashes, apart from an unnamed member's.
const aliasMembershipPath = "/aliasMembership"

// ElementID is the fixed id of the library element with the given qualified
// name (segments as declared, the first its library package); "" for none.
// Normative for a KerML or SysML element, this implementation's for an OpenSysML one.
func ElementID(lang Language, qualifiedName string) string {
	pkg, path, top, ok := split(lang, qualifiedName)
	if !ok {
		return ""
	}
	if top {
		return pkg.String()
	}
	return uuid5(pkg, path).String()
}

// OwningMembershipID is the fixed id of the OwningMembership owning the
// library element with the given qualified name, a library package included.
func OwningMembershipID(lang Language, qualifiedName string) string {
	pkg, path, _, ok := split(lang, qualifiedName)
	if !ok {
		return ""
	}
	return uuid5(pkg, path+owningMembershipPath).String()
}

// split derives the library package's id and the escaped qualified name hashed
// under it; top reports that the name is the package's own.
func split(lang Language, qualifiedName string) (pkg uuid, path string, top, ok bool) {
	if lang.Prefix() == "" || qualifiedName == "" {
		return uuid{}, "", false, false
	}
	segments := strings.Split(qualifiedName, Separator)
	for i, s := range segments {
		segments[i] = EscapeName(s)
	}
	pkg = uuid5(NamespaceURL, lang.Prefix()+segments[0])
	return pkg, strings.Join(segments, Separator), len(segments) == 1, true
}

// EscapeName spells a name as KerML 1.1 §8.3.2.1.2 escapedName does: an identifier or `$` as is,
// anything else, the empty name included, single-quoted with control and quote characters escaped.
func EscapeName(name string) string {
	if name == "$" || isIdentifier(name) {
		return name
	}
	var b strings.Builder
	b.Grow(len(name) + 2)
	b.WriteByte('\'')
	for i, r := range name {
		// name[i] is r itself for the one-byte runes an escape can name.
		if letter, ok := source.EscapeLetter(name[i]); ok {
			b.WriteByte('\\')
			b.WriteByte(letter)
			continue
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// isIdentifier matches [a-zA-Z_][a-zA-Z0-9_]*, ASCII only as the pilot reads it.
func isIdentifier(name string) bool {
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return name != ""
}

// uuid is an RFC 4122 UUID in its binary form.
type uuid [16]byte

// uuid5 is the version 5 name-based UUID of name in the given name space.
func uuid5(space uuid, name string) uuid {
	h := sha1.New() // #nosec G401 -- the hash the UUID version prescribes
	h.Write(space[:])
	h.Write([]byte(name))
	var u uuid
	copy(u[:], h.Sum(nil))
	u[6] = u[6]&0x0f | 0x50
	u[8] = u[8]&0x3f | 0x80
	return u
}

// String spells the UUID in its canonical lowercase 8-4-4-4-12 form.
func (u uuid) String() string {
	var b [36]byte
	hex.Encode(b[0:8], u[0:4])
	b[8] = '-'
	hex.Encode(b[9:13], u[4:6])
	b[13] = '-'
	hex.Encode(b[14:18], u[6:8])
	b[18] = '-'
	hex.Encode(b[19:23], u[8:10])
	b[23] = '-'
	hex.Encode(b[24:36], u[10:16])
	return string(b[:])
}

// IsCanonicalID reports whether s is spelled as String spells a UUID, the only
// spelling ElementID and OwningMembershipID give an id.
func IsCanonicalID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				return false
			}
		}
	}
	return true
}

// mustParse reads a canonical UUID; it is only applied to constants.
func mustParse(s string) uuid {
	var u uuid
	raw := strings.ReplaceAll(s, "-", "")
	if len(raw) != 32 {
		panic("normative: malformed uuid " + s)
	}
	if _, err := hex.Decode(u[:], []byte(raw)); err != nil {
		panic("normative: malformed uuid " + s)
	}
	return u
}
