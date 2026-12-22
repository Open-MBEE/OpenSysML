package codegen

import (
	"fmt"
	"strings"
)

// cSeqPrelude is the collection runtime of a generated C program: an arena the
// run owns, the interpreter's element budget, and the shape-carrying sequence.
const cSeqPrelude = `
/* A collection value is null, one bare scalar, a sequence, or a set (shape). */
enum { SYSML_NULL = 0, SYSML_ONE = 1, SYSML_MANY = 2, SYSML_SET = 3 };

static sysml_int sysml_elements;
static sysml_int sysml_max_elements = SYSML_DEFAULT_MAX_ELEMENTS;

/* The position an index names; an Integer beyond int64 names none. */
static inline sysml_int sysml_pos(sysml_integer i, const char *op) {
	if (__builtin_expect(i.big != NULL, 0)) sysml_failf("index out of range: %s: index %s addresses no position", op, sysml_show_int(i));
	return i.small;
}

/* Charges n materialized elements to the budget a statement releases at its end. */
static inline void sysml_charge(sysml_int n) {
	if (__builtin_expect(__builtin_add_overflow(sysml_elements, n, &sysml_elements) || sysml_elements > sysml_max_elements || sysml_elements < 0, 0))
		sysml_failf("collection element limit exceeded (%lld elements; raise OPENSYSML_MAX_ELEMENTS to allow more)", (long long)sysml_max_elements);
}

static void sysml_mult_fail(const char *where, sysml_int n, sysml_int lo, sysml_int hi) {
	if (n < lo) sysml_failf("%s: multiplicity violation: %lld value(s) bound to a feature with multiplicity lower bound %lld", where, (long long)n, (long long)lo);
	sysml_failf("%s: multiplicity violation: %lld value(s) bound to a feature with multiplicity upper bound %lld", where, (long long)n, (long long)hi);
}

/* The interpreter's description of a collection by shape: "null", "a sequence" or
   "a set", bare without the article; one holding one element is described as one. */
static const char *sysml_describe(int8_t shape, bool bare, const char *one) {
	if (shape == SYSML_NULL) return "null";
	if (shape == SYSML_ONE) return one;
	if (shape == SYSML_SET) return bare ? "set" : "a set";
	return bare ? "sequence" : "a sequence";
}

/* How '===' reads a set: 1 two sets, which are identical as they are equal, 0 a set
   and a value that is not its one member, -1 the operands element by element. */
static inline int sysml_ident_set(int8_t a, sysml_int na, int8_t b, sysml_int nb) {
	if ((a != SYSML_SET && b != SYSML_SET) || !na || !nb) return -1;
	if (a == b) return 1;
	return na == 1 && nb == 1 ? -1 : 0;
}

/* Trims the blanks around a token in place. */
static char *sysml_trim(char *tok) {
	while (*tok == ' ') tok++;
	char *end = tok + strlen(tok);
	while (end > tok && end[-1] == ' ') *--end = 0;
	return tok;
}

/* The next comma of a sequence body outside a string literal, or NULL. */
static char *sysml_next_comma(char *s) {
	bool quoted = false;
	for (; *s; s++) {
		if (quoted && *s == '\\' && s[1]) s++;
		else if (*s == '"') quoted = !quoted;
		else if (!quoted && *s == ',') return s;
	}
	return NULL;
}

static void sysml_seq_open(void) { fputc('[', stdout); }
static void sysml_seq_close(void) { fputc(']', stdout); fputc('\n', stdout); }
static void sysml_seq_sep(sysml_int i) { if (i) fputs(", ", stdout); }
`

// cSeqTemplate is the runtime over one element type: ELEM its C type, SFX its suffix, and
// PRINT, SHOW, KINDOF, KEY, EQ, CANON (a set's order) and SKIP (a NaN) its operations.
const cSeqTemplate = `
typedef struct { int8_t shape; sysml_int len; ELEM *data; } sysml_seq_SFX;

static inline sysml_seq_SFX sysml_null_SFX(void) { return (sysml_seq_SFX){SYSML_NULL, 0, NULL}; }

static inline sysml_seq_SFX sysml_one_SFX(ELEM v) {
	ELEM *p = sysml_alloc(sizeof *p);
	*p = v;
	return (sysml_seq_SFX){SYSML_ONE, 1, p};
}

/* s in the shape a feature's multiplicity gives its values: a multi-valued
   feature holds a sequence, an at-most-one feature its sole element. */
static inline sysml_seq_SFX sysml_held_SFX(sysml_seq_SFX s, int many) {
	if (many && s.shape != SYSML_MANY) { sysml_charge(s.len); return (sysml_seq_SFX){SYSML_MANY, s.len, s.data}; }
	if (!many && s.shape == SYSML_MANY && s.len == 0) return sysml_null_SFX();
	if (!many && s.shape == SYSML_MANY && s.len == 1) return (sysml_seq_SFX){SYSML_ONE, 1, s.data};
	return s;
}

/* An uninitialized sequence of n elements, charged to the budget. */
static sysml_seq_SFX sysml_many_SFX(sysml_int n) {
	sysml_charge(n);
	return (sysml_seq_SFX){SYSML_MANY, n, n ? sysml_alloc((size_t)n * sizeof(ELEM)) : NULL};
}

/* s as the set a feature holds: each member once, the first written, in the canonical
   order (a stable merge sort, then the first of every run of equal members). */
static sysml_seq_SFX sysml_as_set_SFX(sysml_seq_SFX s) {
	sysml_seq_SFX r = sysml_many_SFX(s.len);
	r.shape = SYSML_SET;
	if (!s.len) return r;
	ELEM *from = r.data;
	ELEM *to = sysml_alloc((size_t)s.len * sizeof(ELEM));
	memcpy(from, s.data, (size_t)s.len * sizeof(ELEM));
	for (sysml_int w = 1; w < s.len; w *= 2) {
		for (sysml_int lo = 0; lo < s.len; lo += 2 * w) {
			sysml_int mid = lo + w < s.len ? lo + w : s.len, hi = lo + 2 * w < s.len ? lo + 2 * w : s.len;
			sysml_int i = lo, j = mid, k = lo;
			while (i < mid && j < hi) {
				if (CANON(from[j], from[i]) < 0) to[k++] = from[j++];
				else to[k++] = from[i++];
			}
			while (i < mid) to[k++] = from[i++];
			while (j < hi) to[k++] = from[j++];
		}
		ELEM *t = from;
		from = to;
		to = t;
	}
	sysml_int n = 0;
	for (sysml_int i = 0; i < s.len; i++)
		if (!n || CANON(from[n - 1], from[i]) != 0) from[n++] = from[i];
	r.data = from;
	r.len = n;
	return r;
}

/* s as a sequence-holding feature holds it: a set as the sequence of its members. */
static inline sysml_seq_SFX sysml_as_seq_SFX(sysml_seq_SFX s) {
	if (s.shape == SYSML_SET) s.shape = SYSML_MANY;
	return s;
}

/* Copies s out of the arena when a release to m would reclaim it; NULL when it would not. */
static ELEM *sysml_save_SFX(sysml_seq_SFX s, sysml_mark m) {
	if (!s.len || !sysml_above_mark(s.data, m)) return NULL;
	ELEM *t = malloc((size_t)s.len * sizeof(ELEM));
	if (!t) sysml_fail("out of memory");
	memcpy(t, s.data, (size_t)s.len * sizeof(ELEM));
	SAVEELEMS(t, s.len);
	return t;
}

/* Moves a saved copy back into the arena after the release. */
static void sysml_restore_SFX(sysml_seq_SFX *s, ELEM *t) {
	if (!t) return;
	s->data = sysml_alloc((size_t)s->len * sizeof(ELEM));
	memcpy(s->data, t, (size_t)s->len * sizeof(ELEM));
	RESTOREELEMS(s->data, s->len);
	free(t);
}

/* s with its elements held until the run ends, for a record or a closure keeping it. */
static sysml_kept sysml_keepseq_SFX(sysml_seq_SFX s) {
	if (s.len && sysml_in_arena(s.data)) {
		s.data = sysml_keep(s.data, (size_t)s.len * sizeof(ELEM));
		KEEPELEMS(s.data, s.len);
	}
	return (sysml_kept){s.shape, s.len, s.data};
}

static inline sysml_seq_SFX sysml_keptseq_SFX(sysml_kept h) { return (sysml_seq_SFX){h.shape, h.len, h.data}; }

static sysml_seq_SFX sysml_concat_SFX(int n, const sysml_seq_SFX *parts) {
	sysml_int total = 0;
	for (int i = 0; i < n; i++) total += parts[i].len;
	sysml_seq_SFX r = sysml_many_SFX(total);
	sysml_int k = 0;
	for (int i = 0; i < n; i++) {
		if (parts[i].len) memcpy(r.data + k, parts[i].data, (size_t)parts[i].len * sizeof(ELEM));
		k += parts[i].len;
	}
	return r;
}

/* The one value bound to a [1] feature at where. */
static inline ELEM sysml_one_of_SFX(sysml_seq_SFX s, const char *where) {
	if (__builtin_expect(s.len != 1, 0)) sysml_mult_fail(where, s.len, 1, 1);
	return s.data[0];
}

/* The one scalar an operator needs; fmt takes the shape found, and the
   description of the other operand where the message names both. */
static inline ELEM sysml_scalar_SFX(sysml_seq_SFX s, const char *fmt, bool bare, const char *other) {
	if (__builtin_expect(s.len != 1, 0)) sysml_failf(fmt, sysml_describe(s.shape, bare, ""), other);
	return s.data[0];
}

static inline sysml_seq_SFX sysml_check_SFX(sysml_seq_SFX s, sysml_int lo, sysml_int hi, const char *where) {
	if (__builtin_expect(s.len < lo || (hi >= 0 && s.len > hi), 0)) sysml_mult_fail(where, s.len, lo, hi);
	return s;
}

/* Refuses the first element of s equal to an earlier one, as a write to a unique
   feature at where does; slots hash each element's 1-based first position. */
static sysml_seq_SFX sysml_unique_SFX(sysml_seq_SFX s, const char *where) {
	if (s.len < 2) return s;
	size_t cap = 16;
	while (cap < (size_t)s.len * 2) cap *= 2;
	sysml_int *slots = calloc(cap, sizeof *slots);
	if (!slots) sysml_fail("out of memory");
	for (sysml_int i = 0; i < s.len; i++) {
		ELEM v = s.data[i];
		if (SKIP(v)) continue;
		uint64_t h = KEY(v) * 0x9E3779B97F4A7C15ULL;
		h ^= h >> 32;
		for (size_t k = (size_t)h & (cap - 1);; k = (k + 1) & (cap - 1)) {
			if (!slots[k]) { slots[k] = i + 1; break; }
			if (EQ(s.data[slots[k] - 1], v)) {
				sysml_int first = slots[k];
				const char *text = SHOW(v);
				free(slots);
				sysml_failf("%s: uniqueness violation: %s%s%s%s is written at positions %lld and %lld of a unique feature", where, text, KOPEN, KINDOF(v), KCLOSE, (long long)first, (long long)i + 1);
			}
		}
	}
	free(slots);
	return s;
}

/* Same shape, same elements in order: the '==' of collections; every empty one is null. */
static sysml_bool sysml_eq_SFX(sysml_seq_SFX a, sysml_seq_SFX b) {
	if (a.len == 0 || b.len == 0) return a.len == 0 && b.len == 0;
	if (a.len != b.len) return false;
	for (sysml_int i = 0; i < a.len; i++) if (!EQ(a.data[i], b.data[i])) return false;
	return true;
}

/* Same elements in order whatever the shape: SequenceFunctions::equals, and same
   wherever '===' of two elements is their '=='. */
static sysml_bool sysml_equals_SFX(sysml_seq_SFX a, sysml_seq_SFX b) {
	if (a.len != b.len) return false;
	for (sysml_int i = 0; i < a.len; i++) if (!EQ(a.data[i], b.data[i])) return false;
	return true;
}

static inline ELEM sysml_index_SFX(sysml_seq_SFX s, sysml_integer at) {
	sysml_int i = sysml_pos(at, "sequence index");
	if (__builtin_expect(i < 1 || i > s.len, 0)) sysml_failf("index out of range: sequence index %lld is outside 1..%lld", (long long)i, (long long)s.len);
	return s.data[i - 1];
}

static sysml_bool sysml_contains_SFX(sysml_seq_SFX s, ELEM v) {
	for (sysml_int i = 0; i < s.len; i++) if (EQ(s.data[i], v)) return true;
	return false;
}

static sysml_bool sysml_includes_SFX(sysml_seq_SFX a, sysml_seq_SFX b) {
	for (sysml_int i = 0; i < b.len; i++) if (!sysml_contains_SFX(a, b.data[i])) return false;
	return true;
}

static sysml_bool sysml_includes_only_SFX(sysml_seq_SFX a, sysml_seq_SFX b) {
	return sysml_includes_SFX(a, b) && sysml_includes_SFX(b, a);
}

static sysml_bool sysml_excludes_SFX(sysml_seq_SFX a, sysml_seq_SFX b) {
	for (sysml_int i = 0; i < b.len; i++) if (sysml_contains_SFX(a, b.data[i])) return false;
	return true;
}

static sysml_seq_SFX sysml_union_SFX(sysml_seq_SFX a, sysml_seq_SFX b) {
	sysml_seq_SFX parts[2] = {a, b};
	return sysml_concat_SFX(2, parts);
}

/* The elements of a that b holds (keep) or does not (!keep), in a's order. */
static sysml_seq_SFX sysml_sift_SFX(sysml_seq_SFX a, sysml_seq_SFX b, sysml_bool keep) {
	sysml_int n = 0;
	for (sysml_int i = 0; i < a.len; i++) if (sysml_contains_SFX(b, a.data[i]) == keep) n++;
	sysml_seq_SFX r = sysml_many_SFX(n);
	sysml_int k = 0;
	for (sysml_int i = 0; i < a.len; i++) if (sysml_contains_SFX(b, a.data[i]) == keep) r.data[k++] = a.data[i];
	return r;
}

static sysml_seq_SFX sysml_including_at_SFX(sysml_seq_SFX a, sysml_seq_SFX b, sysml_integer at) {
	sysml_int i = sysml_pos(at, "SequenceFunctions::includingAt");
	if (i < 1 || i > a.len + 1) sysml_failf("index out of range: SequenceFunctions::includingAt insertion index %lld is outside 1..%lld", (long long)i, (long long)(a.len + 1));
	sysml_seq_SFX parts[3] = {{SYSML_MANY, i - 1, a.data}, b, {SYSML_MANY, a.len - (i - 1), a.data + (i - 1)}};
	return sysml_concat_SFX(3, parts);
}

static sysml_seq_SFX sysml_subsequence_SFX(sysml_seq_SFX s, sysml_integer from, sysml_integer to, sysml_bool has_end) {
	sysml_int start = sysml_pos(from, "SequenceFunctions::subsequence");
	sysml_int end = has_end ? sysml_pos(to, "SequenceFunctions::subsequence") : s.len;
	if (start < 1) sysml_failf("index out of range: SequenceFunctions::subsequence start index %lld is outside 1..%lld", (long long)start, (long long)s.len);
	if (start > end) return sysml_many_SFX(0);
	if (end > s.len) sysml_failf("index out of range: SequenceFunctions::subsequence end index %lld is outside 1..%lld", (long long)end, (long long)s.len);
	sysml_seq_SFX part = {SYSML_MANY, end - start + 1, s.data + (start - 1)};
	return sysml_concat_SFX(1, &part);
}

static sysml_seq_SFX sysml_excluding_at_SFX(sysml_seq_SFX s, sysml_integer from, sysml_integer to, sysml_bool has_end) {
	sysml_int start = sysml_pos(from, "SequenceFunctions::excludingAt");
	sysml_int end = has_end ? sysml_pos(to, "SequenceFunctions::excludingAt") : start;
	if (start < 1 || start > s.len + 1) sysml_failf("index out of range: SequenceFunctions::excludingAt start index %lld is outside 1..%lld", (long long)start, (long long)(s.len + 1));
	if (end < 1) sysml_failf("index out of range: SequenceFunctions::excludingAt end index %lld is outside 1..*", (long long)end);
	if (end > s.len) end = s.len;
	sysml_seq_SFX parts[2] = {{SYSML_MANY, start - 1, s.data}, {SYSML_MANY, s.len - end, s.data + end}};
	return sysml_concat_SFX(2, parts);
}

static inline sysml_seq_SFX sysml_head_SFX(sysml_seq_SFX s) {
	return s.len ? (sysml_seq_SFX){SYSML_ONE, 1, s.data} : sysml_null_SFX();
}

static inline sysml_seq_SFX sysml_last_SFX(sysml_seq_SFX s) {
	return s.len ? (sysml_seq_SFX){SYSML_ONE, 1, s.data + s.len - 1} : sysml_null_SFX();
}

static sysml_seq_SFX sysml_tail_SFX(sysml_seq_SFX s) {
	if (s.len == 0) return sysml_many_SFX(0);
	sysml_seq_SFX part = {SYSML_MANY, s.len - 1, s.data + 1};
	return sysml_concat_SFX(1, &part);
}

/* A sequence collected element by element, charged as it grows. */
static void sysml_push_SFX(sysml_seq_SFX *r, sysml_int *cap, ELEM v) {
	sysml_charge(1);
	if (r->len == *cap) {
		*cap = *cap ? *cap * 2 : 8;
		ELEM *data = sysml_alloc((size_t)*cap * sizeof(ELEM));
		if (r->len) memcpy(data, r->data, (size_t)r->len * sizeof(ELEM));
		r->data = data;
	}
	r->data[r->len++] = v;
}

static void sysml_append_SFX(sysml_seq_SFX *r, sysml_int *cap, sysml_seq_SFX s) {
	for (sysml_int i = 0; i < s.len; i++) sysml_push_SFX(r, cap, s.data[i]);
}

static void sysml_print_seq_SFX(sysml_seq_SFX s) {
	if (s.shape == SYSML_NULL) { puts("null"); return; }
	if (s.shape == SYSML_ONE) { PRINT(s.data[0]); fputc('\n', stdout); return; }
	sysml_seq_open();
	for (sysml_int i = 0; i < s.len; i++) { sysml_seq_sep(i); PRINT(s.data[i]); }
	sysml_seq_close();
}

/* Parses a collection argument in the notation the interpreter reads and
   prints: null, a bare value, (a, b, ...) with (a) a bare value, [a, b, ...]. */
static sysml_seq_SFX sysml_parse_seq_SFX(const char *s, const char *name) {
	if (strcmp(s, "null") == 0) return sysml_null_SFX();
	if (s[0] != '(' && s[0] != '[') return sysml_one_SFX(sysml_parse_ELEMNAME(s, name));
	size_t n = strlen(s);
	if (n < 2 || s[n - 1] != (s[0] == '(' ? ')' : ']')) {
		fprintf(stderr, "argument %s: %s is not a sequence (a, b, ...)\n", name, s);
		exit(2);
	}
	char *body = strndup(s + 1, n - 2);
	if (!body) sysml_fail("out of memory");
	sysml_int count = 1;
	for (char *c = body; (c = sysml_next_comma(c)); c++) count++;
	if (s[0] == '(' && count == 1 && n > 2) {
		sysml_seq_SFX r = sysml_one_SFX(sysml_parse_ELEMNAME(sysml_trim(body), name));
		free(body);
		return r;
	}
	sysml_seq_SFX r = {SYSML_MANY, 0, n > 2 ? sysml_alloc((size_t)count * sizeof(ELEM)) : NULL};
	if (n > 2) {
		char *tok = body;
		for (char *comma; (comma = sysml_next_comma(tok)); tok = comma + 1) {
			*comma = 0;
			r.data[r.len++] = sysml_parse_ELEMNAME(sysml_trim(tok), name);
		}
		r.data[r.len++] = sysml_parse_ELEMNAME(sysml_trim(tok), name);
	}
	free(body);
	return r;
}
`

// cSeqTyped is the runtime that differs by element type: ranges and
// aggregation over numbers, truth over Booleans, widening to Real.
const cSeqTyped = `
/* SequenceFunctions::same over numbers: each element '===' its counterpart. */
static sysml_bool sysml_same_num(sysml_seq_num a, sysml_seq_num b) {
	if (a.len != b.len) return false;
	for (sysml_int i = 0; i < a.len; i++) if (!sysml_nsame(a.data[i], b.data[i])) return false;
	return true;
}

/* '===' of two collections of numbers: '==' with each element '===' its counterpart. */
static sysml_bool sysml_ident_num(sysml_seq_num a, sysml_seq_num b) {
	if (a.len == 0 || b.len == 0) return a.len == 0 && b.len == 0;
	return sysml_same_num(a, b);
}

static sysml_seq_int sysml_at_least_seq(sysml_seq_int s, sysml_int lo, const char *type) {
	for (sysml_int i = 0; i < s.len; i++) sysml_at_least(s.data[i], lo, type);
	return s;
}

/* Spends a step, then an element, per element of an n-element range, failing
   at the element where the interpreter's range does. */
static void sysml_range_charge(sysml_int n) {
	sysml_int room = sysml_max_steps - sysml_steps;
	if (n > room && room <= sysml_max_elements - sysml_elements) sysml_step_fail();
	sysml_charge(n);
	sysml_steps += n;
}

/* The range between bounds beyond int64, charged and sized element by element
   as the interpreter's is: a bound is held as given, each successor is checked. */
static sysml_seq_int sysml_big_range(sysml_integer lo, sysml_integer hi) {
	sysml_int cap = 16;
	sysml_seq_int r = {SYSML_MANY, 0, sysml_alloc((size_t)cap * sizeof(sysml_integer))};
	for (sysml_integer v = lo;; v = sysml_add(v, SYSML_I(1))) {
		sysml_range_charge(1);
		if (r.len == cap) {
			sysml_integer *grown = sysml_alloc((size_t)cap * 2 * sizeof(sysml_integer));
			memcpy(grown, r.data, (size_t)cap * sizeof(sysml_integer));
			r.data = grown;
			cap *= 2;
		}
		r.data[r.len++] = v;
		if (sysml_ieq(v, hi)) return r;
	}
}

static sysml_seq_int sysml_range(sysml_integer lo, sysml_integer hi) {
	if (sysml_icmp(lo, hi) > 0) return sysml_many_int(0);
	if (lo.big || hi.big) return sysml_big_range(lo, hi);
	/* The count of an int64 range can itself be beyond int64; no budget admits that many. */
	uint64_t span = (uint64_t)hi.small - (uint64_t)lo.small;
	sysml_int n = span >= (uint64_t)INT64_MAX ? INT64_MAX : (sysml_int)span + 1;
	sysml_range_charge(n);
	sysml_seq_int r = {SYSML_MANY, n, sysml_alloc((size_t)n * sizeof(sysml_integer))};
	for (sysml_int i = 0; i < n; i++) r.data[i] = SYSML_I(lo.small + i);
	return r;
}

/* The Real copy of an Integer collection, charged like any other materialized collection. */
static sysml_seq_real sysml_widen_int(sysml_seq_int s) {
	sysml_charge(s.len);
	sysml_seq_real r = {s.shape, s.len, s.len ? sysml_alloc((size_t)s.len * sizeof(sysml_real)) : NULL};
	for (sysml_int i = 0; i < s.len; i++) r.data[i] = sysml_to_real(s.data[i]);
	return r;
}

static sysml_seq_real sysml_widen_num(sysml_seq_num s) {
	sysml_charge(s.len);
	sysml_seq_real r = {s.shape, s.len, s.len ? sysml_alloc((size_t)s.len * sizeof(sysml_real)) : NULL};
	for (sysml_int i = 0; i < s.len; i++) r.data[i] = sysml_num_real(s.data[i]);
	return r;
}

/* The number copy of an Integer or Real collection, each element keeping its kind. */
static sysml_seq_num sysml_nums_int(sysml_seq_int s) {
	sysml_charge(s.len);
	sysml_seq_num r = {s.shape, s.len, s.len ? sysml_alloc((size_t)s.len * sizeof(sysml_num)) : NULL};
	for (sysml_int i = 0; i < s.len; i++) r.data[i] = sysml_ni(s.data[i]);
	return r;
}

static sysml_seq_num sysml_nums_real(sysml_seq_real s) {
	sysml_charge(s.len);
	sysml_seq_num r = {s.shape, s.len, s.len ? sysml_alloc((size_t)s.len * sizeof(sysml_num)) : NULL};
	for (sysml_int i = 0; i < s.len; i++) r.data[i] = sysml_nr(s.data[i]);
	return r;
}

/* Folds numbers from the Integer identity: Integer arithmetic while both
   operands hold Integers, Real arithmetic once one does not. */
static sysml_num sysml_nfold(sysml_seq_num s, bool product, const char *op) {
	sysml_num acc = sysml_ni(SYSML_I(product ? 1 : 0));
	for (sysml_int i = 0; i < s.len; i++) {
		sysml_num v = s.data[i];
		if (!acc.real && !v.real) {
			acc.i = product ? sysml_mul(acc.i, v.i) : sysml_add(acc.i, v.i);
			continue;
		}
		acc = sysml_nr(product ? sysml_num_real(acc) * sysml_num_real(v) : sysml_num_real(acc) + sysml_num_real(v));
		if (isinf(acc.r)) sysml_failf("arithmetic overflow: %s is not a finite Real", op);
	}
	return acc;
}

/* The hash key of a number: a whole one hashes as the Integer it equals. */
static inline uint64_t sysml_num_key(sysml_num n) {
	if (!n.real) return sysml_int_key(n.i);
	if (sysml_isign(n.den)) {
		sysml_mark mark = sysml_arena_mark();
		sysml_integer q;
		uint64_t k = sysml_exact_quot(n.i, n.den, &q) ? sysml_int_key(q) : sysml_real_key(n.r);
		sysml_arena_release(mark);
		return k;
	}
	if (n.r == trunc(n.r)) return sysml_int_key(sysml_int_of_real(n.r));
	return sysml_real_key(n.r);
}

static sysml_integer sysml_isum(sysml_seq_int s) {
	sysml_integer acc = SYSML_I(0);
	for (sysml_int i = 0; i < s.len; i++) acc = sysml_add(acc, s.data[i]);
	return acc;
}

static sysml_integer sysml_iproduct(sysml_seq_int s) {
	sysml_integer acc = SYSML_I(1);
	for (sysml_int i = 0; i < s.len; i++) acc = sysml_mul(acc, s.data[i]);
	return acc;
}

static sysml_real sysml_rsum(sysml_seq_real s, const char *op) {
	sysml_real acc = 0;
	for (sysml_int i = 0; i < s.len; i++) {
		acc += s.data[i];
		if (isinf(acc)) sysml_failf("arithmetic overflow: %s is not a finite Real", op);
	}
	return acc;
}

static sysml_real sysml_rproduct(sysml_seq_real s, const char *op) {
	sysml_real acc = 1;
	for (sysml_int i = 0; i < s.len; i++) {
		acc *= s.data[i];
		if (isinf(acc)) sysml_failf("arithmetic overflow: %s is not a finite Real", op);
	}
	return acc;
}

static sysml_bool sysml_all_true(sysml_seq_bool s) {
	for (sysml_int i = 0; i < s.len; i++) if (!s.data[i]) return false;
	return true;
}

static sysml_bool sysml_any_true(sysml_seq_bool s) {
	for (sysml_int i = 0; i < s.len; i++) if (s.data[i]) return true;
	return false;
}


static void sysml_save_nums(sysml_num *t, sysml_int n) {
	for (sysml_int i = 0; i < n; i++) {
		sysml_save_ints(&t[i].i, 1);
		sysml_save_ints(&t[i].den, 1);
	}
}

static void sysml_restore_nums(sysml_num *d, sysml_int n) {
	for (sysml_int i = 0; i < n; i++) {
		sysml_restore_ints(&d[i].i, 1);
		sysml_restore_ints(&d[i].den, 1);
	}
}

static void sysml_keep_nums(sysml_num *d, sysml_int n) {
	for (sysml_int i = 0; i < n; i++) {
		d[i].i = sysml_keep_int(d[i].i);
		d[i].den = sysml_keep_int(d[i].den);
	}
}
static void sysml_print_bool(sysml_bool v) { fputs(v ? "true" : "false", stdout); }
static const char *sysml_show_bool(sysml_bool v) { return v ? "true" : "false"; }
static const char *sysml_show_real(sysml_real r) {
	char *text = sysml_alloc(64);
	sysml_format_real(r, text, 64);
	return text;
}

/* The hash key of a Real: its bits, with both zeros as one key since they compare equal. */
static inline uint64_t sysml_real_key(sysml_real r) {
	uint64_t k;
	if (r == 0) r = 0;
	memcpy(&k, &r, sizeof k);
	return k;
}
`

// cSeqSuffix names the element type of a collection in the C runtime.
func cSeqSuffix(t Type) string {
	if t.IsEnum() {
		return fmt.Sprintf("enum%d", t.Elem().Enum.ID)
	}
	if t.IsFn() {
		return "fn"
	}
	if t.IsRec() {
		return "rec"
	}
	switch t.Elem() {
	case TypeInt:
		return "int"
	case TypeReal:
		return "real"
	case TypeNum:
		return "num"
	case TypeString:
		return "str"
	}
	return "bool"
}

// cSeqRuntime is the collection runtime instantiated for every element type.
func cSeqRuntime() string {
	var b strings.Builder
	b.WriteString(cSeqPrelude)
	b.WriteString(cStrRuntime)
	// Element printers precede the template; the Real printer is the scalar one.
	b.WriteString("\nstatic void sysml_print_bool(sysml_bool v);\nstatic void sysml_print_real_value(sysml_real r);\n")
	b.WriteString("static void sysml_save_nums(sysml_num *t, sysml_int n);\nstatic void sysml_restore_nums(sysml_num *d, sysml_int n);\nstatic void sysml_keep_nums(sysml_num *d, sysml_int n);\nstatic const char *sysml_show_real(sysml_real r);\nstatic const char *sysml_show_bool(sysml_bool v);\nstatic inline uint64_t sysml_real_key(sysml_real r);\n")
	b.WriteString("static inline uint64_t sysml_num_key(sysml_num n);\n")
	b.WriteString("#define SYSML_SCALAR_EQ(a, b) ((a) == (b))\n#define SYSML_NEVER(v) false\n#define SYSML_SCALAR_CMP(a, b) (((a) > (b)) - ((a) < (b)))\n#define SYSML_NO_ORDER(a, b) 0\n#define SYSML_KIND_INT(v) \"an Integer\"\n#define SYSML_KIND_REAL(v) \"a Real\"\n#define SYSML_KIND_BOOL(v) \"a Boolean\"\n#define SYSML_KIND_STR(v) \"string\"\n#define SYSML_NO_ELEMS(t, n) ((void)0)\n")
	for _, t := range []Type{TypeInt, TypeReal, TypeBool, TypeNum, TypeString} {
		printer := "sysml_print_" + cSeqSuffix(t)
		kind, key, skip, eq := "SYSML_KIND_INT", "(uint64_t)", "SYSML_NEVER", "SYSML_SCALAR_EQ"
		canon := map[Type]string{TypeInt: "sysml_icmp", TypeReal: "SYSML_SCALAR_CMP", TypeBool: "SYSML_SCALAR_CMP", TypeNum: "sysml_ncmp", TypeString: "sysml_str_cmp"}[t]
		show, save, restore, keep := "sysml_show_"+cSeqSuffix(t), "SYSML_NO_ELEMS", "SYSML_NO_ELEMS", "SYSML_NO_ELEMS"
		switch t {
		case TypeInt:
			printer, key, eq, show = "sysml_print_int_value", "sysml_int_key", "sysml_ieq", "sysml_show_int"
			save, restore, keep = "sysml_save_ints", "sysml_restore_ints", "sysml_keep_ints"
		case TypeString:
			printer, kind, key, skip, eq = "sysml_print_str_value", "SYSML_KIND_STR", "sysml_str_key", "SYSML_NEVER", "sysml_str_eq"
			show, save, restore, keep = "sysml_show_str", "sysml_save_texts", "sysml_restore_texts", "sysml_keep_texts"
		case TypeReal:
			printer, kind, key, skip = "sysml_print_real_value", "SYSML_KIND_REAL", "sysml_real_key", "isnan"
		case TypeBool:
			kind = "SYSML_KIND_BOOL"
		case TypeNum:
			printer, kind, key, skip, eq = "sysml_print_num_value", "sysml_num_kind", "sysml_num_key", "SYSML_NEVER", "sysml_num_eq"
			show, save, restore, keep = "sysml_show_num", "sysml_save_nums", "sysml_restore_nums", "sysml_keep_nums"
		}
		r := strings.NewReplacer("ELEMNAME", cSeqSuffix(t), "ELEM", cType(t), "SFX", cSeqSuffix(t), "PRINT", printer,
			"KINDOF", kind, "KEY", key, "SKIP", skip, "EQ", eq, "CANON", canon,
			"SHOW", show, "SAVEELEMS", save, "RESTOREELEMS", restore, "KEEPELEMS", keep, "KOPEN", `" ("`, "KCLOSE", `")"`)
		b.WriteString(r.Replace(cSeqTemplate))
	}
	b.WriteString(cSeqTyped)
	return b.String()
}

// cWhere is a C string literal for the binding a diagnostic names.
func cWhere(where string) string {
	return cString(where)
}

// seqExpr emits a collection expression; ok is false for a scalar node.
func (e *cEmitter) seqExpr(x Expr) (string, bool) {
	switch x := x.(type) {
	case NullLit:
		return fmt.Sprintf("sysml_null_%s()", cSeqSuffix(x.T)), true
	case SeqLit:
		return e.seqLit(x), true
	case ToMany:
		return fmt.Sprintf("sysml_one_%s(%s)", cSeqSuffix(x.X.Type()), e.expr(x.X)), true
	case Held:
		switch x.As {
		case HeldSet:
			return fmt.Sprintf("sysml_as_set_%s(%s)", cSeqSuffix(x.X.Type()), e.expr(x.X)), true
		case HeldSeq:
			return fmt.Sprintf("sysml_as_seq_%s(%s)", cSeqSuffix(x.X.Type()), e.expr(x.X)), true
		}
		many := 0
		if x.Many {
			many = 1
		}
		return fmt.Sprintf("sysml_held_%s(%s, %d)", cSeqSuffix(x.X.Type()), e.expr(x.X), many), true
	case ToOne:
		sfx := cSeqSuffix(x.X.Type())
		if x.Where != "" {
			return fmt.Sprintf("sysml_one_of_%s(%s, %s)", sfx, e.expr(x.X), cWhere(x.Where)), true
		}
		other := `""`
		if x.Other != nil {
			other = fmt.Sprintf("sysml_describe(%s.shape, %t, %s)", e.expr(x.Other), x.Bare, cString(x.OtherOne))
		}
		return fmt.Sprintf("sysml_scalar_%s(%s, %s, %t, %s)", sfx, e.expr(x.X), cWhere(x.Fail), x.Bare, other), true
	case Let:
		return fmt.Sprintf("({ %s %s = %s; (void)%s; %s; })", cType(x.Value.Type()), cLocal(x.Name), e.expr(x.Value), cLocal(x.Name), e.expr(x.In)), true
	case Checked:
		return e.checked(x), true
	case Coalesce:
		e.temps++
		l := fmt.Sprintf("sysml_t%d", e.temps)
		return fmt.Sprintf("({ %s %s = %s; %s.len ? %s : %s; })", cType(x.T), l, e.expr(x.L), l, l, e.expr(x.R)), true
	case SeqEq:
		return e.sequenced([]Expr{x.L, x.R}, func(v []string) string {
			eq := fmt.Sprintf("sysml_eq_%s(%s, %s)", cSeqSuffix(x.L.Type()), v[0], v[1])
			if x.Ident {
				same := eq
				if x.L.Type().Elem() == TypeNum {
					same = fmt.Sprintf("sysml_ident_num(%s, %s)", v[0], v[1])
				}
				eq = fmt.Sprintf("({ int sysml_k = sysml_ident_set(%[1]s.shape, %[1]s.len, %[2]s.shape, %[2]s.len); sysml_k < 0 ? %[3]s : sysml_k && %[4]s; })", v[0], v[1], same, eq)
			}
			if x.Neq {
				return "(!" + eq + ")"
			}
			return eq
		}), true
	case Index:
		return e.sequenced([]Expr{x.Seq, x.I}, func(v []string) string {
			return fmt.Sprintf("sysml_index_%s(%s, %s)", cSeqSuffix(x.Seq.Type()), v[0], v[1])
		}), true
	case RangeExpr:
		return e.sequenced([]Expr{x.Lo, x.Hi}, func(v []string) string {
			return fmt.Sprintf("sysml_range(%s, %s)", v[0], v[1])
		}), true
	case SeqCall:
		return e.sequenced(x.Args, func(v []string) string { return e.seqCall(x, v) }), true
	case Fold:
		return e.fold(x), true
	case Framed:
		e.temps++
		r := fmt.Sprintf("sysml_t%d", e.temps)
		return fmt.Sprintf("({ sysml_enter(); %s %s = %s; sysml_leave(); %s; })", cType(x.Type()), r, e.expr(x.X), r), true
	case Sampled:
		return fmt.Sprintf("({ %s %s; })", e.sample(x.S), e.expr(x.In)), true
	}
	return "", false
}

// sample declares a Sample's two variables and fills them one frame deeper; the domain is an
// argument, evaluated before the frame. Each pair is the three elements a collected SamplePair is.
func (e *cEmitter) sample(s Sample) string {
	e.temps++
	n := e.temps
	dom, rng := cLocal(s.Dom), cLocal(s.Rng)
	dsfx, rsfx := cSeqSuffix(s.DomType()), cSeqSuffix(s.RngType())
	x := s.Body.Params[0]
	var b strings.Builder
	fmt.Fprintf(&b, "sysml_seq_%s %s = {SYSML_MANY, 0, NULL}; sysml_seq_%s %s = {SYSML_MANY, 0, NULL}; ", dsfx, dom, rsfx, rng)
	st := s.Steps
	fmt.Fprintf(&b, "{ %s sysml_s%d = %s; sysml_int sysml_c%d = 0, sysml_d%d = 0; sysml_enter(); sysml_step(%d); ", cType(s.Seq.Type()), n, e.expr(s.Seq), n, n, st.Enter)
	fmt.Fprintf(&b, "for (sysml_int sysml_i = 0; sysml_i < sysml_s%d.len; sysml_i++) { %s %s = sysml_s%d.data[sysml_i]; sysml_step(%d); %s sysml_v%d = %s; sysml_step(%d); ", n, cType(x.Type), cLocal(x.Name), n, st.Before, cType(s.Body.Body.Type()), n, e.expr(s.Body.Body), st.After)
	fmt.Fprintf(&b, "sysml_push_%s(&%s, &sysml_c%d, %s); sysml_push_%s(&%s, &sysml_d%d, sysml_v%d); sysml_charge(1); } sysml_step(%d); } sysml_leave();", dsfx, dom, n, cLocal(x.Name), rsfx, rng, n, n, st.Done)
	return b.String()
}

// seqLit concatenates the operands' elements, evaluated left to right.
func (e *cEmitter) seqLit(x SeqLit) string {
	sfx := cSeqSuffix(x.T)
	if len(x.Elems) == 0 {
		return fmt.Sprintf("sysml_many_%s(0)", sfx)
	}
	parts := make([]Expr, len(x.Elems))
	for i, el := range x.Elems {
		if el.Type().Scalar() {
			parts[i] = ToMany{X: el}
		} else {
			parts[i] = el
		}
	}
	return e.sequenced(parts, func(v []string) string {
		return fmt.Sprintf("sysml_concat_%s(%d, (sysml_seq_%s[]){%s})", sfx, len(v), sfx, strings.Join(v, ", "))
	})
}

// checked binds a collection: multiplicity first, then the elements' range,
// then their uniqueness.
func (e *cEmitter) checked(x Checked) string {
	sfx := cSeqSuffix(x.X.Type())
	v := e.expr(x.X)
	if x.M != MultAny {
		v = fmt.Sprintf("sysml_check_%s(%s, %d, %d, %s)", sfx, v, x.M.Lower, x.M.Upper, cWhere(x.Where))
	}
	if x.R != RangeAny {
		v = fmt.Sprintf("sysml_at_least_seq(%s, %d, \"%s\")", v, x.R.Lower(), x.R)
	}
	if x.Unique {
		v = fmt.Sprintf("sysml_unique_%s(%s, %s)", sfx, v, cWhere(x.Where))
	}
	return v
}

// seqCall applies a value operation to its evaluated operands.
func (e *cEmitter) seqCall(x SeqCall, v []string) string {
	sfx := cSeqSuffix(x.Args[0].Type())
	switch x.Op {
	case SeqSize:
		return "SYSML_I(" + v[0] + ".len)"
	case SeqIsEmpty:
		return "(" + v[0] + ".len == 0)"
	case SeqNotEmpty:
		return "(" + v[0] + ".len != 0)"
	case SeqIncludes:
		return fmt.Sprintf("sysml_includes_%s(%s, %s)", sfx, v[0], v[1])
	case SeqIncludesOnly:
		return fmt.Sprintf("sysml_includes_only_%s(%s, %s)", sfx, v[0], v[1])
	case SeqExcludes:
		return fmt.Sprintf("sysml_excludes_%s(%s, %s)", sfx, v[0], v[1])
	case SeqEquals:
		return fmt.Sprintf("sysml_equals_%s(%s, %s)", sfx, v[0], v[1])
	case SeqSame:
		if x.Args[0].Type().Elem() == TypeNum {
			return fmt.Sprintf("sysml_same_num(%s, %s)", v[0], v[1])
		}
		return fmt.Sprintf("sysml_equals_%s(%s, %s)", sfx, v[0], v[1])
	case SeqUnion, SeqIncluding:
		return fmt.Sprintf("sysml_union_%s(%s, %s)", sfx, v[0], v[1])
	case SeqIntersection:
		return fmt.Sprintf("sysml_sift_%s(%s, %s, true)", sfx, v[0], v[1])
	case SeqExcluding:
		return fmt.Sprintf("sysml_sift_%s(%s, %s, false)", sfx, v[0], v[1])
	case SeqIncludingAt:
		return fmt.Sprintf("sysml_including_at_%s(%s, %s, %s)", sfx, v[0], v[1], v[2])
	case SeqSubsequence, SeqExcludingAt:
		name := "subsequence"
		if x.Op == SeqExcludingAt {
			name = "excluding_at"
		}
		end, has := "SYSML_I(0)", "false"
		if len(v) == 3 {
			end, has = v[2], "true"
		}
		return fmt.Sprintf("sysml_%s_%s(%s, %s, %s, %s)", name, sfx, v[0], v[1], end, has)
	case SeqHead:
		return fmt.Sprintf("sysml_head_%s(%s)", sfx, v[0])
	case SeqTail:
		return fmt.Sprintf("sysml_tail_%s(%s)", sfx, v[0])
	case SeqLast:
		return fmt.Sprintf("sysml_last_%s(%s)", sfx, v[0])
	case SeqAllTrue:
		return fmt.Sprintf("sysml_all_true(%s)", v[0])
	case SeqAnyTrue:
		return fmt.Sprintf("sysml_any_true(%s)", v[0])
	case SeqSum, SeqProduct:
		if x.T == TypeNum {
			return fmt.Sprintf("sysml_nfold(%s, %t, %s)", v[0], x.Op == SeqProduct, cString(x.Op.Name()))
		}
		fn := map[SeqOp]string{SeqSum: "sum", SeqProduct: "product"}[x.Op]
		if x.T == TypeInt {
			return fmt.Sprintf("sysml_i%s(%s)", fn, v[0])
		}
		return fmt.Sprintf("sysml_r%s(%s, %s)", fn, v[0], cString(x.Op.Name()))
	}
	e.err = fmt.Errorf("codegen: C emitter has no case for collection operation %s", x.Op)
	return "0"
}

// fold emits a body operation as a loop in a statement expression; the
// body's parameters and locals are block-scoped C variables.
func (e *cEmitter) fold(x Fold) string {
	e.temps++
	n := e.temps
	seq := fmt.Sprintf("sysml_s%d", n)
	elem := x.Seq.Type().Elem()
	sfx := cSeqSuffix(elem)
	var b strings.Builder
	fmt.Fprintf(&b, "({ %s %s = %s; ", cType(x.Seq.Type()), seq, e.expr(x.Seq))
	if x.Steps > 0 {
		fmt.Fprintf(&b, "sysml_step(%d); ", x.Steps)
	}
	// bind opens the loop body with the parameters bound to args.
	bind := func(args ...string) string {
		var s strings.Builder
		for i, p := range x.Body.Params {
			fmt.Fprintf(&s, "%s %s = %s; ", cType(p.Type), cLocal(p.Name), args[i])
		}
		return s.String()
	}
	at := seq + ".data[sysml_i]"
	body := e.expr(x.Body.Body)
	loop := fmt.Sprintf("for (sysml_int sysml_i = 0; sysml_i < %s.len; sysml_i++) { ", seq)
	switch x.Op {
	case SeqSelect, SeqReject:
		keep := "true"
		if x.Op == SeqReject {
			keep = "false"
		}
		fmt.Fprintf(&b, "sysml_seq_%s sysml_r%d = {SYSML_MANY, 0, %s.len ? sysml_alloc((size_t)%s.len * sizeof(%s)) : NULL}; ", sfx, n, seq, seq, cType(elem))
		fmt.Fprintf(&b, "%s%sif (%s == %s) sysml_r%d.data[sysml_r%d.len++] = %s; } ", loop, bind(at), body, keep, n, n, at)
		fmt.Fprintf(&b, "sysml_charge(sysml_r%d.len); sysml_r%d; })", n, n)
	case SeqSelectOne:
		fmt.Fprintf(&b, "sysml_seq_%s sysml_r%d = sysml_null_%s(); ", sfx, n, sfx)
		fmt.Fprintf(&b, "%s%sif (%s) { sysml_r%d = (sysml_seq_%s){SYSML_ONE, 1, %s.data + sysml_i}; break; } } ", loop, bind(at), body, n, sfx, seq)
		fmt.Fprintf(&b, "sysml_r%d; })", n)
	case SeqCollect:
		rsfx := cSeqSuffix(x.T)
		fmt.Fprintf(&b, "sysml_seq_%s sysml_r%d = {SYSML_MANY, 0, NULL}; sysml_int sysml_c%d = 0; ", rsfx, n, n)
		add := fmt.Sprintf("sysml_push_%s(&sysml_r%d, &sysml_c%d, %s)", rsfx, n, n, body)
		if x.Body.Body.Type().Many() {
			add = fmt.Sprintf("sysml_append_%s(&sysml_r%d, &sysml_c%d, %s)", rsfx, n, n, body)
		}
		fmt.Fprintf(&b, "%s%s%s; } sysml_r%d; })", loop, bind(at), add, n)
	case SeqForAll, SeqExists:
		universal := x.Op == SeqForAll
		fmt.Fprintf(&b, "sysml_bool sysml_r%d = %t; ", n, universal)
		fmt.Fprintf(&b, "%s%sif (%s != %t) { sysml_r%d = %t; break; } } ", loop, bind(at), body, universal, n, !universal)
		fmt.Fprintf(&b, "sysml_r%d; })", n)
	case SeqReduce:
		fmt.Fprintf(&b, "sysml_seq_%s sysml_r%d = sysml_null_%s(); if (%s.len) { %s sysml_a%d = %s.data[0]; ", sfx, n, sfx, seq, cType(elem), n, seq)
		fmt.Fprintf(&b, "for (sysml_int sysml_i = 1; sysml_i < %s.len; sysml_i++) { %ssysml_a%d = %s; } ", seq, bind(fmt.Sprintf("sysml_a%d", n), at), n, body)
		fmt.Fprintf(&b, "sysml_r%d = sysml_one_%s(sysml_a%d); } sysml_r%d; })", n, sfx, n, n)
	case SeqMinimize, SeqMaximize:
		less := "<"
		if x.Op == SeqMaximize {
			less = ">"
		}
		fmt.Fprintf(&b, "if (!%s.len) sysml_fail(\"multiplicity violation: %s requires a collection of at least one element\"); ", seq, x.Op.Name())
		fmt.Fprintf(&b, "%s sysml_r%d = %s; ", cType(x.T), n, cZero(x.T))
		better := fmt.Sprintf("sysml_v%d %s sysml_r%d", n, less, n)
		if x.T == TypeInt {
			better = fmt.Sprintf("sysml_icmp(sysml_v%d, sysml_r%d) %s 0", n, n, less)
		}
		if x.T == TypeNum {
			better = fmt.Sprintf("sysml_ncmp(sysml_v%d, sysml_r%d) %s 0", n, n, less)
		}
		fmt.Fprintf(&b, "%s%s%s sysml_v%d = %s; if (sysml_i == 0 || %s) sysml_r%d = sysml_v%d; } ", loop, bind(at), cType(x.T), n, body, better, n, n)
		fmt.Fprintf(&b, "sysml_r%d; })", n)
	default:
		e.err = fmt.Errorf("codegen: C emitter has no case for body operation %s", x.Op)
	}
	return b.String()
}

// forEach iterates a collection; a bare scalar is not iterable.
func (e *cEmitter) forEach(s ForEach) {
	e.temps++
	seq := fmt.Sprintf("sysml_s%d", e.temps)
	elem := s.Seq.Type().Elem()
	e.linef("{ %s %s = %s;", cType(s.Seq.Type()), seq, e.expr(s.Seq))
	e.indent++
	if elem == TypeNum {
		e.linef("if (%s.shape == SYSML_ONE) sysml_failf(\"type mismatch: 'for' iterates a collection, and %%s is not one\", sysml_num_kind(%s.data[0]));", seq, seq)
	} else {
		e.linef("if (%s.shape == SYSML_ONE) sysml_fail(\"type mismatch: 'for' iterates a collection, and %s is not one\");", seq, article(elem))
	}
	mark := e.arenaMark()
	e.linef("for (sysml_int sysml_i = 0; sysml_i < %s.len; sysml_i++) {", seq)
	e.indent++
	e.linef("sysml_step(1);")
	e.linef("%s %s = %s.data[sysml_i];", cType(elem), cLocal(s.Var), seq)
	e.block(s.Body)
	e.compact(escapingSeqs(s), mark)
	e.indent--
	e.linef("}")
	e.indent--
	e.linef("}")
}

// article names a scalar type as the interpreter's diagnostics do.
func article(t Type) string {
	if t == TypeInt {
		return "an Integer"
	}
	return "a " + t.String()
}
