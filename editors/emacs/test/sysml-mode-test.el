;;; sysml-mode-test.el --- Tests for sysml-mode  -*- lexical-binding: t; -*-

;; Copyright The OpenSysML Authors
;; SPDX-License-Identifier: Apache-2.0

;;; Commentary:

;; Run with `make emacs-test' from the repository root.

;;; Code:

(require 'cl-lib)
(require 'ert)
(require 'ert-x)
(require 'imenu)
(require 'sysml-mode)
(require 'sysml-test)

;; No test reads or writes the answers of whoever runs the suite.
(setq sysml-project-builds-file
      (expand-file-name "builds.eld" (make-temp-file "sysml-test" t)))

(defconst sysml-test--dir
  (file-name-directory (or load-file-name buffer-file-name))
  "Directory holding this file.")

(defconst sysml-test--repo
  (expand-file-name "../../../" sysml-test--dir)
  "Root of the OpenSysML checkout.")

(defmacro sysml-test--with-buffer (mode text &rest body)
  "Run BODY in a fontified MODE buffer holding TEXT."
  (declare (indent 2))
  `(with-temp-buffer
     (insert ,text)
     (funcall ,mode)
     (font-lock-ensure)
     (goto-char (point-min))
     ,@body))

(defun sysml-test--face-of (needle &optional nth)
  "Return the face at the start of the NTH (default 1st) occurrence of NEEDLE."
  (goto-char (point-min))
  (dotimes (_ (or nth 1))
    (let ((case-fold-search nil))
    (unless (search-forward needle nil t)
      (error "%S not found" needle))))
  (let ((face (get-text-property (match-beginning 0) 'face)))
    (if (listp face) (car face) face)))

(defun sysml-test--faces (mode text expected)
  "Assert that in MODE, TEXT gives each (NEEDLE FACE [NTH]) of EXPECTED."
  (sysml-test--with-buffer mode text
    (dolist (case expected)
      (should (equal (list (car case) (sysml-test--face-of (car case) (nth 2 case)))
                     (list (car case) (nth 1 case)))))))

;;;; Keywords

(ert-deftest sysml-mode-every-category-has-a-face ()
  (dolist (group sysml-mode-keyword-groups)
    (should (alist-get (car group) sysml--category-faces))))

(ert-deftest sysml-mode-every-keyword-is-highlighted ()
  (dolist (group sysml-mode-keyword-groups)
    (let ((face (alist-get (car group) sysml--category-faces)))
      (dolist (word (cdr group))
        (sysml-test--with-buffer #'sysml-mode (concat "x " word " y;")
          (should (equal (list word (sysml-test--face-of (concat " " word " ")))
                         (list word nil)))
          (goto-char 3)
          (should (equal (list word (get-text-property (point) 'face))
                         (list word face))))))))

(ert-deftest sysml-mode-contextual-words-are-per-language ()
  (sysml-test--faces #'sysml-mode "chain c; var v;"
                     '(("chain" sysml-contextual-keyword-face)
                       ("var" nil)))
  (sysml-test--faces #'kerml-mode "var feature v;"
                     '(("var" sysml-contextual-keyword-face))))

(ert-deftest sysml-mode-keywords-match-whole-words ()
  (sysml-test--faces #'sysml-mode "attribute partial; attribute subsetsX;"
                     '(("partial" nil) ("subsetsX" nil))))

;;;; Names and types

(ert-deftest sysml-mode-declaration-names ()
  (sysml-test--faces #'sysml-mode
                     "standard library package Lib { part def 'Quoted Def'; alias A for B; part def P::'Q R'::Engine; }"
                     '(("Lib" sysml-declaration-name-face)
                       ("P::" sysml-namespace-face)
                       ("'Q R'::" sysml-quoted-name-face)
                       ("Engine" sysml-declaration-name-face)
                       ("'Quoted Def'" sysml-declaration-name-face)
                       ("A " sysml-declaration-name-face)
                       ("library" sysml-modifier-keyword-face))))

(ert-deftest sysml-mode-type-references ()
  (sysml-test--faces #'sysml-mode
                     "part e : Engine; part p ::> Base; part q :>> A::B::c; attribute x :> 'Q R';"
                     '(("Engine" sysml-type-reference-face)
                       (":" sysml-operator-face)
                       ("Base" sysml-type-reference-face)
                       ("::>" sysml-operator-face)
                       ("A::" sysml-namespace-face)
                       ("B::" sysml-namespace-face)
                       ("c;" sysml-type-reference-face)
                       ("'Q R'" sysml-type-reference-face))))

(ert-deftest sysml-mode-names-in-comments-are-text ()
  (sysml-test--faces #'sysml-mode "// part def Foo : Bar\npart p;"
                     '(("Foo" font-lock-comment-face)
                       ("Bar" font-lock-comment-face))))

(ert-deftest sysml-mode-assignment-is-not-a-typing ()
  (sysml-test--faces #'sysml-mode "attribute x := y;"
                     '((":=" sysml-operator-face) ("y" nil))))

(ert-deftest sysml-mode-qualified-names ()
  (sysml-test--faces #'sysml-mode "private import ScalarValues::*;"
                     '(("ScalarValues" sysml-namespace-face)
                       ("*" sysml-operator-face))))

;;;; Literals

(ert-deftest sysml-mode-numbers ()
  (sysml-test--faces #'sysml-mode "attribute a = 32.0 + .5e+3 + 1e9; attribute r = 1..2;"
                     '(("32.0" sysml-number-face)
                       (".5e+3" sysml-number-face)
                       ("1e9" sysml-number-face)
                       ("1." sysml-number-face)
                       (".." sysml-operator-face)
                       ("2;" sysml-number-face))))

(ert-deftest sysml-mode-strings-and-escapes ()
  (sysml-test--faces #'sysml-mode "attribute s = \"a \\\" // b\"; part 'x\\'y';"
                     '(("\"a" font-lock-string-face)
                       ("\\\"" sysml-escape-face)
                       ("// b" font-lock-string-face)
                       ("'x" sysml-quoted-name-face))))

(ert-deftest sysml-mode-keywords-inside-quoted-names-are-not-highlighted ()
  (sysml-test--faces #'sysml-mode "part 'part def';"
                     '(("part def" sysml-quoted-name-face))))

;;;; Comments

(ert-deftest sysml-mode-comment-forms ()
  (sysml-test--with-buffer #'sysml-mode
      "// line part\n/* block part */\n//* note\n   part */\npart p;\n"
    (dolist (needle '("line part" "block part" "note" "part */"))
      (goto-char (point-min))
      (search-forward needle)
      (should (nth 4 (syntax-ppss (match-beginning 0)))))
    (should (eq (sysml-test--face-of "//*") 'font-lock-comment-delimiter-face))
    (goto-char (point-min))
    (search-forward "part p")
    (should-not (nth 8 (syntax-ppss (match-beginning 0))))
    (should (eq (sysml-test--face-of "part p") 'sysml-declaration-keyword-face))))

(ert-deftest sysml-mode-note-opener-inside-a-string-is-text ()
  (sysml-test--with-buffer #'sysml-mode "attribute s = \"//* x\"; part p;"
    (goto-char (point-min))
    (search-forward "part p")
    (should-not (nth 8 (syntax-ppss (match-beginning 0))))))

(ert-deftest sysml-mode-comment-dwim-uses-line-notes ()
  (with-temp-buffer
    (sysml-mode)
    (insert "part p;")
    (comment-region (point-min) (point-max))
    (should (equal (buffer-string) "// part p;"))))

;;;; Indentation

(ert-deftest sysml-mode-indents-like-the-formatter ()
  "The formatter's continuation fixture must indent to its golden."
  (let ((in (expand-file-name "internal/syntax/format/testdata/continuation.sysml" sysml-test--repo))
        (golden (expand-file-name "internal/syntax/format/testdata/continuation.golden.sysml"
                                  sysml-test--repo)))
    (with-temp-buffer
      (insert-file-contents in)
      (sysml-mode)
      (indent-region (point-min) (point-max))
      (should (equal (buffer-string)
                     (with-temp-buffer (insert-file-contents golden) (buffer-string)))))))

(defun sysml-test--indented (text)
  "Return TEXT as `sysml-mode' indents it."
  (with-temp-buffer
    (insert text)
    (sysml-mode)
    (indent-region (point-min) (point-max))
    (buffer-string)))

(ert-deftest sysml-mode-indents-clause-operands-under-their-keyword ()
  (should (equal (sysml-test--indented "dependency\nfrom\na,\nb\nto c;\npart p;\n")
                 "dependency\n    from\n        a,\n        b\n    to c;\npart p;\n"))
  ;; A clause whose keyword did not begin its line is an ordinary continuation.
  (should (equal (sysml-test--indented "dependency from\na,\nb to c;\n")
                 "dependency from\n    a,\n    b to c;\n")))

(ert-deftest sysml-mode-indents-a-statement-after-a-body-at-its-own-level ()
  (should (equal (sysml-test--indented "part def A {\ndoc /* d */\n:>> m = 1;\n}\n:> B;\n")
                 "part def A {\n    doc /* d */\n    :>> m = 1;\n}\n:> B;\n")))

(ert-deftest sysml-mode-reads-clause-keywords-only-as-code ()
  (should (equal (sysml-test--indented "part 'from'\nx; // to\npart y\n\"and\";\n")
                 "part 'from'\nx; // to\npart y\n\"and\";\n")))

(ert-deftest sysml-mode-indents-past-a-multi-line-note ()
  (should (equal (sysml-test--indented "part a //* a\nnote */\nsubsets\nb;\n//* n */\npart c;\n")
                 "part a //* a\nnote */\n    subsets\n        b;\n//* n */\npart c;\n")))

(ert-deftest sysml-mode-reads-a-long-statement-once ()
  "Indenting the lines of one statement costs in their number, not its square."
  (let ((lines 1000)
        (reads 0))
    (with-temp-buffer
      (insert "package P { attribute table = (\n")
      (dotimes (i lines) (insert (format "%d,\n" i)))
      (insert "0); }\n")
      (sysml-mode)
      (let ((count (lambda (&rest _) (setq reads (1+ reads)))))
        (advice-add 'sysml--read-token :before count)
        (unwind-protect
            (indent-region (point-min) (point-max))
          (advice-remove 'sysml--read-token count)))
      (goto-char (point-min))
      (forward-line 1)
      (should (looking-at-p "        0,$"))
      (goto-char (point-max))
      (forward-line -1)
      (should (looking-at-p "        0); }$")))
    ;; Each line reads the two tokens of the line above it and its own first.
    (should (< reads (* 4 lines)))))

(ert-deftest sysml-mode-indents-anew-after-an-edit-above ()
  (sysml-test--with-buffer #'sysml-mode "part a\nsubsets\nb;\n"
    (indent-region (point-min) (point-max))
    (should (equal (buffer-string) "part a\n    subsets\n        b;\n"))
    ;; Ending the statement on the first line changes what the others are.
    (end-of-line)
    (insert ";")
    (indent-region (point-min) (point-max))
    (should (equal (buffer-string) "part a;\nsubsets\n    b;\n"))
    ;; A line indented on its own reads the statement as it now stands.
    (goto-char (point-min))
    (end-of-line)
    (delete-char -1)
    (forward-line 2)
    (indent-according-to-mode)
    (should (equal (buffer-string) "part a\nsubsets\n        b;\n"))))

(ert-deftest sysml-mode-indents-a-blank-line-as-the-text-to-come ()
  (dolist (case '(("attribute t = 1 +\n" . 4)
                  ("part rim subsets\n" . 4)
                  ("dependency\n    from\n" . 8)
                  ("dependency\n    from a;\n" . 0)
                  ("part def A {\n    doc /* d */\n" . 4)))
    (with-temp-buffer
      (insert (car case))
      (sysml-mode)
      (indent-according-to-mode)
      (should (= (current-column) (cdr case))))))

(ert-deftest sysml-mode-indents-nesting-and-closing-braces ()
  (with-temp-buffer
    (insert "package P {\npart def A {\nattribute x;\n}\n}\n")
    (sysml-mode)
    (indent-region (point-min) (point-max))
    (should (equal (buffer-string)
                   "package P {\n    part def A {\n        attribute x;\n    }\n}\n"))))

(ert-deftest sysml-mode-leaves-comment-text-alone ()
  (with-temp-buffer
    (insert "package P {\n/* a\n      keep\n */\n}\n")
    (sysml-mode)
    (indent-region (point-min) (point-max))
    (should (equal (buffer-string) "package P {\n    /* a\n      keep\n */\n}\n"))))

(ert-deftest sysml-mode-respects-indent-offset ()
  (with-temp-buffer
    (insert "package P {\npart p;\n}\n")
    (sysml-mode)
    (setq-local sysml-indent-offset 2)
    (indent-region (point-min) (point-max))
    (should (equal (buffer-string) "package P {\n  part p;\n}\n"))))

;;;; Filling

(defun sysml-test--filled (text needle column)
  "Return TEXT after `fill-paragraph' at NEEDLE with `fill-column' COLUMN."
  (with-temp-buffer
    (insert text)
    (sysml-mode)
    (setq fill-column column)
    (goto-char (point-min))
    (search-forward needle)
    (goto-char (match-beginning 0))
    (fill-paragraph)
    (buffer-substring-no-properties (point-min) (point-max))))

(ert-deftest sysml-mode-fills-a-block-comment-paragraph-alone ()
  (should (equal (sysml-test--filled
                  "part def A {
    doc
    /* The system shall normally be available to its users extent, except in exceptional
     * circumstances of a frequency and duration not to exceed maxDowntime each
     * downtimePeriod.
     */
    attribute extent : String;
}
" "circumstances" 50)
                 "part def A {
    doc
    /* The system shall normally be available to
     * its users extent, except in exceptional
     * circumstances of a frequency and duration
     * not to exceed maxDowntime each
     * downtimePeriod.
     */
    attribute extent : String;
}
")))

(ert-deftest sysml-mode-fills-a-comment-from-the-line-it-opens-on ()
  (should (equal (sysml-test--filled
                  "part p {\n    doc /* one two three four five six seven eight nine ten eleven */\n}\n"
                  "doc" 30)
                 "part p {
    doc /* one two three four
         * five six seven
         * eight nine ten
         * eleven */
}
"))
  (should (equal (sysml-test--filled
                  "part a; //* one two three four five six seven eight nine ten */\n" "part" 30)
                 "part a; //* one two three four
          * five six seven
          * eight nine ten */
")))

(ert-deftest sysml-mode-fills-a-comment-but-not-the-code-before-it ()
  (should (equal (sysml-test--filled
                  "attribute veryLongName : SomeVeryLongType /* note text here */\n" "note" 30)
                 "attribute veryLongName : SomeVeryLongType /* note
                                           * text
                                           * here */
")))

(ert-deftest sysml-mode-fills-a-comment-without-closing-it-early ()
  (let ((filled (sysml-test--filled
                 "/* A long note about /tmp paths\n *without padding\n */\npart p;\n" "about" 21)))
    (should (equal filled "/* A long note about\n * /tmp paths without\n * padding\n */\npart p;\n"))
    (with-temp-buffer
      (insert filled)
      (sysml-mode)
      (goto-char (point-min))
      (search-forward "tmp")
      (should (nth 4 (syntax-ppss))))))

(ert-deftest sysml-mode-fills-nothing-after-the-last-paragraph-of-a-comment ()
  (let ((comment "/*\n * One two three four five.\n *\n */\n"))
    (should (equal (sysml-test--filled comment " *\n */" 20) comment))))

(ert-deftest sysml-mode-fills-the-last-paragraph-from-the-closing-line ()
  (dolist (needle '(" */" "*/"))
    (should (equal (sysml-test--filled "/* one two three\n * four five\n */\n" needle 30)
                   "/* one two three four five\n */\n")))
  (let ((comment "/*\n * One two three four five.\n *\n */\n"))
    (should (equal (sysml-test--filled comment "*/" 20) comment))))

(ert-deftest sysml-mode-fills-the-last-paragraph-of-an-unfinished-comment ()
  (with-temp-buffer
    (insert "/*\n * One two three four five six.\n")
    (sysml-mode)
    (setq fill-column 20)
    (fill-paragraph)
    (should (equal (buffer-string) "/*\n * One two three\n * four five six.\n")))
  (let ((comment "/*\n * One two three four five six.\n *\n"))
    (with-temp-buffer
      (insert comment)
      (sysml-mode)
      (setq fill-column 20)
      (fill-paragraph)
      (should (equal (buffer-string) comment)))))

(ert-deftest sysml-mode-fills-the-last-list-item-from-after-its-closer ()
  (should (equal (sysml-test--filled
                  "/*\n * - One two three.\n * - Four five six seven eight. */\npart p;\n"
                  "\npart" 20)
                 "/*\n * - One two three.\n * - Four five six\n *   seven eight. */\npart p;\n")))

(ert-deftest sysml-mode-fills-a-comment-from-after-its-end ()
  (should (equal (sysml-test--filled "doc /* one two three four five */\n" "\n" 20)
                 "doc /* one two three\n     * four five */\n"))
  (should (equal (sysml-test--filled "/* one\n * two three four five six */ part p;\n" "part" 20)
                 "/* one two three\n * four five six */ part p;\n")))

(ert-deftest sysml-mode-fills-one-list-item-of-a-comment ()
  (should (equal (sysml-test--filled
                  "/*
 * Conventions
 *   - Short names, e.g. <'S3'>. They can be used in references.
 *   - A need is traced to its scenario with a dependency annotated
 *     #IdentifiedIn.
 *   - Next item.
 */
" "traced" 40)
                 "/*
 * Conventions
 *   - Short names, e.g. <'S3'>. They can be used in references.
 *   - A need is traced to its scenario
 *     with a dependency annotated
 *     #IdentifiedIn.
 *   - Next item.
 */
")))

(ert-deftest sysml-mode-fills-a-list-item-on-the-opening-line-with-a-hanging-indent ()
  (should (equal (sysml-test--filled
                  "/* - Short names can be used in references.\n * - Next item.\n */\n"
                  "names" 30)
                 "/* - Short names can be used\n *   in references.\n * - Next item.\n */\n")))

(ert-deftest sysml-mode-fills-a-line-note-as-notes ()
  (should (equal (sysml-test--filled
                  "part p; // a line note that is long and should be filled as a line comment\n"
                  "line note" 40)
                 "part p; // a line note that is long and
        // should be filled as a line
        // comment
")))

(ert-deftest sysml-mode-joins-adjacent-line-notes ()
  (should (equal (sysml-test--filled "// one two\n// three four\npart p;\n" "one" 70)
                 "// one two three four\npart p;\n")))

(ert-deftest sysml-mode-pads-the-marker-of-a-wrapped-line-note ()
  (should (equal (sysml-test--filled "//Note: keep it *readable* here.\npart p;\n" "Note" 15)
                 "//Note: keep it\n// *readable*\n// here.\npart p;\n")))

(ert-deftest sysml-mode-fills-one-list-item-of-line-notes ()
  (should (equal (sysml-test--filled
                  "// - Install the package now\n// - Restart Emacs\npart p;\n" "Install" 20)
                 "// - Install the\n//   package now\n// - Restart Emacs\npart p;\n")))

(ert-deftest sysml-mode-hangs-a-line-note-list-item-filled-from-its-continuation ()
  (dolist (needle '("Install" "using"))
    (should (equal (sysml-test--filled
                    "// - Install the package\n// using the package manager\npart p;\n"
                    needle 20)
                   "// - Install the\n//   package using\n//   the package\n//   manager\npart p;\n"))))

(ert-deftest sysml-mode-fills-line-notes-with-their-own-marker ()
  (should (equal (sysml-test--filled
                  "/// one two three four five six seven\n/// eight nine\npart p;\n" "one" 30)
                 "/// one two three four five\n/// six seven eight nine\npart p;\n"))
  (let ((code "// one two\n/// three four\n//five six\npart p;\n"))
    (should (equal (sysml-test--filled code "one" 70) code))))

(ert-deftest sysml-mode-fills-line-notes-under-the-first ()
  (should (equal (sysml-test--filled
                  "part a; // one two three four five six\n// seven\npart b;\n" "one" 30)
                 "part a; // one two three four
        // five six seven
part b;
"))
  (should (equal (sysml-test--filled
                  "        // one two three four five six\n    // seven\npart b;\n" "one" 30)
                 "        // one two three four
        // five six seven
part b;
")))

(ert-deftest sysml-mode-fills-a-line-note-after-a-comment-on-its-line ()
  (dolist (mode '(sysml-mode kerml-mode))
    (should (equal (with-temp-buffer
                     (insert "part p; /* c1 words */ // note that is long and goes past the fill column for sure\n"
                             "part def Following;\n")
                     (funcall mode)
                     (setq fill-column 40)
                     (search-backward "note")
                     (fill-paragraph)
                     (buffer-string))
                   "part p; /* c1 words */ // note that is
                       // long and goes
                       // past the fill
                       // column for
                       // sure
part def Following;
")))
  (should (equal (sysml-test--filled
                  "/* one two three four five six\n * seven */ // a note that is long enough to wrap\npart p;\n"
                  "note" 30)
                 "/* one two three four five six
 * seven */ // a note that is
            // long enough to
            // wrap
part p;
"))
  (should (equal (sysml-test--filled
                  "part p; //* n */ ///one two three four five six seven\n" "one" 30)
                 "part p; //* n */ ///one two
                 /// three
                 /// four five
                 /// six seven
")))

(ert-deftest sysml-mode-joins-the-notes-below-a-line-note-after-a-comment ()
  (should (equal (sysml-test--filled
                  "/* c */ // one two three four five\n// six seven\n/// eight\n// - nine\npart p;\n"
                  "one" 24)
                 "/* c */ // one two three
        // four five six
        // seven
/// eight
// - nine
part p;
")))

(defun sysml-test--filled-in (mode text line column &optional justify)
  "Return TEXT in MODE after `fill-paragraph' at the end of LINE.
`fill-column' is COLUMN and JUSTIFY is the argument of `fill-paragraph'."
  (with-temp-buffer
    (insert text)
    (funcall mode)
    (setq fill-column column)
    (goto-char (point-min))
    (forward-line (1- line))
    (end-of-line)
    (fill-paragraph justify)
    (buffer-substring-no-properties (point-min) (point-max))))

(ert-deftest sysml-mode-justifies-only-the-text-of-a-trailing-comment ()
  (dolist (mode '(sysml-mode kerml-mode))
    (should (equal (sysml-test--filled-in
                    mode
                    "part 'a b'; /* c d */ // note that is long and goes past the fill column for sure\n"
                    1 44 'full)
                   "part 'a b'; /* c d */ // note  that is  long
                      // and  goes past  the
                      // fill   column   for
                      // sure\n"))
    (should (equal (sysml-test--filled-in
                    mode
                    "part 'a b' : 'c d'; // note that is longer and goes past the fill column for sure\n"
                    1 44 'full)
                   "part 'a b' : 'c d'; // note  that is  longer
                    // and  goes   past  the
                    // fill column for sure\n"))
    (should (equal (sysml-test--filled-in
                    mode
                    "part 'a b' : 'c d'; /* one two three fourfourfour five six seven eight nine */\n"
                    1 44 'full)
                   "part 'a b' : 'c d'; /* one     two     three
                     * fourfourfour five six
                     * seven eight nine */\n"))))

(ert-deftest sysml-mode-justifies-a-trailing-comment-whatever-the-default ()
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (default '(none full))
      (let ((default-justification default))
        (should (equal (sysml-test--filled-in
                        mode
                        "part 'a b'; /* c d */ // note that is long and goes past the fill column for sure\n"
                        1 44 'full)
                       "part 'a b'; /* c d */ // note  that is  long
                      // and  goes past  the
                      // fill   column   for
                      // sure\n"))
        (should (equal (sysml-test--filled-in
                        mode
                        "part 'a b' : 'c d'; // note that is longer and goes past the fill column for sure\n"
                        1 44 'full)
                       "part 'a b' : 'c d'; // note  that is  longer
                    // and  goes   past  the
                    // fill column for sure\n"))
        (should (equal (sysml-test--filled-in
                        mode
                        "part 'a b' : 'c d'; /* one two three fourfourfour five six seven eight nine */\n"
                        1 44 'full)
                       "part 'a b' : 'c d'; /* one     two     three
                     * fourfourfour five six
                     * seven eight nine */\n"))))
    ;; Without a prefix argument a default of `none' fills nothing, as in
    ;; a note alone on its line.
    (let ((default-justification 'none))
      (dolist (text '("part 'a b'; /* c d */ // note that is long and goes past the fill column for sure\n"
                      "part 'a b' : 'c d'; // note that is longer and goes past the fill column for sure\n"
                      "part 'a b' : 'c d'; /* one two three fourfourfour five six seven eight nine */\n"
                      "// note that is long and goes past the fill column for sure\n"))
        (should (equal (sysml-test--filled-in mode text 1 44) text))))
    ;; The code keeps its spacing when it is indented, and when the text is
    ;; set flush right.
    (dolist (opener '("//" "/*"))
      (should (string-prefix-p
               (concat "  part 'a b'; " opener " note  that is  longer\n")
               (sysml-test--filled-in
                mode
                (concat "  part 'a b'; " opener " note that is longer and goes past the fill column for sure\n")
                1 38 'full)))
      (let ((default-justification 'right))
        (should (string-prefix-p
                 (concat "  part 'a b'; " opener "   note that is longer\n")
                 (sysml-test--filled-in
                  mode
                  (concat "  part 'a b'; " opener " note that is longer and goes past the fill column for sure\n")
                  1 38)))))
    ;; Without a prefix argument a default of `full' justifies the same way.
    (let ((default-justification 'full))
      (should (equal (sysml-test--filled-in
                      mode
                      "part 'a b' : 'c d'; // note that is longer and goes past the fill column for sure\n"
                      1 44)
                     "part 'a b' : 'c d'; // note  that is  longer
                    // and  goes   past  the
                    // fill column for sure\n")))))

(ert-deftest sysml-mode-fills-nothing-at-an-empty-line-note-ending-the-buffer ()
  "An empty `//' note with no newline after it is left as it is."
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (text '("//" "///" "  //" "part p;\n//" "// one two\n//"
                    "part p; //" "/* c */ //"))
      (should (equal (sysml-test--filled-in mode text
                                            (1+ (cl-count ?\n text)) 30)
                     text))
      (should (equal (sysml-test--filled-in mode text
                                            (1+ (cl-count ?\n text)) 30 'full)
                     text)))
    ;; Blanks after the marker are part of the same line, which is the last.
    (dolist (text '("// " "//\t" "/// " "  //  " "part p;\n// " "// one two three\n// "
                    "part p; // " "/* c */ // "))
      (dolist (justify '(nil full))
        (should (equal (sysml-test--filled-in mode text
                                              (1+ (cl-count ?\n text)) 30 justify)
                       text))))
    ;; The paragraph above it is still filled from its own lines.
    (should (equal (sysml-test--filled-in mode "// one two three four five six seven\n//" 1 20)
                   "// one two three\n// four five six\n// seven\n//"))))

(ert-deftest sysml-mode-leaves-an-empty-line-note-below-a-paragraph ()
  "An empty `//' note below a paragraph is not joined to it."
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (text '("// one two three\n//\n" "// one two three\n///\n"
                    "part p; // one two three\n//\n"
                    "/* c */ // one two three\n//\n"))
      (should (equal (sysml-test--filled-in mode text 2 30) text)))))

(ert-deftest sysml-mode-leaves-the-last-line-of-a-justified-comment-ragged ()
  "The last text line of a paragraph is not stretched to the fill column."
  (dolist (mode '(sysml-mode kerml-mode))
    (should (equal (sysml-test--filled-in
                    mode
                    "/** one two three four five six seven eight nine ten eleven twelve\n */\n"
                    1 30 'full)
                   (concat "/** one  two  three four  five\n"
                           " * six  seven  eight nine  ten\n"
                           " * eleven twelve\n"
                           " */\n")))
    (should (equal (sysml-test--filled-in
                    mode
                    "/** one two three four five six seven eight nine ten eleven twelve\n *\n * more words here\n */\n"
                    1 30 'full)
                   (concat "/** one  two  three four  five\n"
                           " * six  seven  eight nine  ten\n"
                           " * eleven twelve\n"
                           " *\n"
                           " * more words here\n"
                           " */\n")))
    (should (equal (sysml-test--filled-in
                    mode
                    "part p; /* one two three four five six seven eight nine ten eleven twelve\n */\n"
                    1 30 'full)
                   (concat "part p; /* one two  three four\n"
                           "         * five    six   seven\n"
                           "         * eight    nine   ten\n"
                           "         * eleven twelve\n"
                           " */\n")))
    (should (equal (sysml-test--filled-in
                    mode
                    "part p; // one two three four five six seven eight nine ten eleven twelve\n"
                    1 30 'full)
                   (concat "part p; // one two  three four\n"
                           "        // five    six   seven\n"
                           "        // eight    nine   ten\n"
                           "        // eleven twelve\n")))))

(ert-deftest sysml-mode-keeps-words-whole-when-a-comment-is-set-flush-right ()
  "The spaces squeezed before the text of a comment do not split its word."
  (dolist (mode '(sysml-mode kerml-mode))
    (let ((filled (concat "/*  one two three fourfourfour\n"
                          " *   five six seven eight nine\n"
                          " *               ten eleven */\n")))
      (should (equal (sysml-test--filled-in
                      mode
                      "/*  one two three fourfourfour five six seven eight nine ten eleven */\n"
                      1 30 'right)
                     filled))
      (let ((default-justification 'right))
        (should (equal (sysml-test--filled-in
                        mode
                        "/* one two three fourfourfour five six seven eight nine ten eleven */\n"
                        1 30)
                       filled))
        ;; Filled again, the text set flush right is the same.
        (should (equal (sysml-test--filled-in mode filled 1 30) filled))))
    (let ((default-justification 'right)
          (filled (concat "part 'a b'; /*   one two three\n"
                          "             *    fourfourfour\n"
                          "             *  five six seven\n"
                          "             *  eight nine ten\n"
                          "             *       eleven */\n")))
      (should (equal (sysml-test--filled-in
                      mode
                      "part 'a b'; /*  one two three fourfourfour five six seven eight nine ten eleven */\n"
                      1 30)
                     filled))
      (should (equal (sysml-test--filled-in mode filled 1 30) filled)))))

(ert-deftest sysml-mode-fills-a-trailing-comment-ragged-when-asked-for-none ()
  "A justification of `none' fills a trailing comment as it does a `//' note."
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (default-justification '(left full))
      (should (equal (sysml-test--filled-in
                      mode "// one two three four five six seven eight nine\n" 1 24 'none)
                     "// one two three four\n// five six seven eight\n// nine\n"))
      (should (equal (sysml-test--filled-in
                      mode "part p; // one two three four five six seven eight nine\n" 1 24 'none)
                     (concat "part p; // one two three\n"
                             "        // four five six\n"
                             "        // seven eight\n"
                             "        // nine\n")))
      (should (equal (sysml-test--filled-in
                      mode "/* c */ // one two three four five six seven eight nine\n" 1 24 'none)
                     (concat "/* c */ // one two three\n"
                             "        // four five six\n"
                             "        // seven eight\n"
                             "        // nine\n")))
      (should (equal (sysml-test--filled-in
                      mode "part p; /* one two three four five six seven eight nine */\n" 1 24 'none)
                     (concat "part p; /* one two three\n"
                             "         * four five six\n"
                             "         * seven eight\n"
                             "         * nine */\n"))))))

(ert-deftest sysml-mode-fills-a-line-note-paragraph-from-any-of-its-lines ()
  "The notes below a trailing note are its paragraph from each of their lines."
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (code '("part p; " "part p; /* c */ "))
      (let* ((pad (make-string (length code) ?\s))
             (text (concat code "// note that is longer and goes past\n"
                           pad "// the fill column for sure and some more words here\n"))
             (lines (lambda (&rest notes)
                      (concat code (car notes) "\n"
                              (mapconcat (lambda (note) (concat pad note "\n"))
                                         (cdr notes) ""))))
             (column (+ (length code) 18)))
        (dolist (line '(1 2))
          (should (equal (sysml-test--filled-in mode text line column)
                         (funcall lines "// note that is" "// longer and goes" "// past the fill"
                                  "// column for sure" "// and some more" "// words here")))
          (should (equal (sysml-test--filled-in mode text line column 'full)
                         (funcall lines "// note   that  is" "// longer and goes"
                                  "// past  the  fill" "// column for sure"
                                  "// and  some  more" "// words here"))))))
    ;; A list item still begins a paragraph of its own.
    (should (equal (sysml-test--filled-in
                    mode "part p; // one two\n// - three four five six seven eight nine\n" 2 24)
                   "part p; // one two\n// - three four five six\n//   seven eight nine\n"))))

(ert-deftest sysml-mode-keeps-the-indentation-of-a-nested-item-set-flush-right ()
  "Setting a nested list item flush right or centred keeps its mark indented."
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (case '(("// - top item\n//   - nested one two three four five six seven eight nine ten\n"
                     2 30
                     "// - top item\n//   -    nested one two three\n//         four five six seven\n//              eight nine ten\n")
                    ("part p; //   - nested one two three four five six seven eight nine ten\n"
                     1 30
                     "part p; //   -  nested one two\n        //     three four five\n        //     six seven eight\n        //            nine ten\n")
                    ("/*\n * - top item\n *   - nested one two three four five six seven eight nine ten\n */\n"
                     3 30
                     "/*\n * - top item\n *   -    nested one two three\n *         four five six seven\n *              eight nine ten\n */\n")))
      (pcase-let ((`(,text ,line ,column ,right) case))
        (should (equal (sysml-test--filled-in mode text line column 'right) right))
        (dolist (justify '(right center))
          (let ((filled (sysml-test--filled-in mode text line column justify)))
            (should (string-match-p "\\(?://\\| \\*\\)   - " filled))
            ;; Filled again, the item is the same.
            (should (equal (sysml-test--filled-in mode filled line column justify)
                           filled))))))))

(ert-deftest sysml-mode-justifies-a-later-comment-paragraph-after-its-star ()
  "Justifying a paragraph below the first of a `/* */' comment keeps its ` *'."
  (dolist (mode '(sysml-mode kerml-mode))
    (let ((text (concat "/*\n * intro\n *\n"
                        " * second paragraph one two three four five six seven eight nine ten\n"
                        " */\n")))
      (should (equal (sysml-test--filled-in mode text 4 30 'right)
                     (concat "/*\n * intro\n *\n"
                             " *    second paragraph one two\n"
                             " *   three four five six seven\n"
                             " *              eight nine ten\n"
                             " */\n")))
      (dolist (justify '(right center full))
        (let ((filled (sysml-test--filled-in mode text 4 30 justify)))
          (dolist (line (split-string filled "\n" t))
            (should (string-match-p "\\`\\(?:/\\*\\| \\*\\)" line)))
          (should (equal (sysml-test--filled-in mode filled 4 30 justify) filled)))))))

(ert-deftest sysml-mode-fills-a-comment-set-to-no-justification-when-asked ()
  "A `justification' property of `none' stops only a fill that names none."
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (case '(("/*\n * intro\n *\n * second paragraph one two three four five six seven eight nine ten\n */\n"
                     4
                     "/*\n * intro\n *\n * second  paragraph  one  two\n * three  four five  six seven\n * eight nine ten\n */\n")
                    ("part p; /* second paragraph one two three four five six seven eight */\n"
                     1
                     "part p; /* second    paragraph\n         * one two  three four\n         * five    six   seven\n         * eight */\n")
                    ("// second paragraph one two three four five six seven eight nine ten\n"
                     1
                     "// second  paragraph  one  two\n// three  four five  six seven\n// eight nine ten\n")
                    ("part p; // second paragraph one two three four five six seven eight nine ten\n"
                     1
                     "part p; // second    paragraph\n        // one two  three four\n        // five    six   seven\n        // eight nine ten\n")))
      (pcase-let ((`(,text ,line ,full) case))
        (dolist (fill `((nil . ,text) (full . ,full)))
          (with-temp-buffer
            (insert text)
            (funcall mode)
            (setq fill-column 30)
            (put-text-property (point-min) (point-max) 'justification 'none)
            (goto-char (point-min))
            (forward-line (1- line))
            (end-of-line)
            (fill-paragraph (car fill))
            (should (equal (buffer-substring-no-properties (point-min) (point-max))
                           (cdr fill)))))))))

(ert-deftest sysml-mode-reads-the-justification-of-a-comment-from-its-text ()
  "A `justification' of `none' on the lines alone, not their newlines, holds."
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (case '(("// second paragraph one two three four five six seven eight nine ten\n" 1)
                    ("// second paragraph one two three\n// four five six seven eight nine ten\n" 2)
                    ("part p; // second paragraph one two three four five six seven eight nine ten\n" 1)
                    ("/* second paragraph one two three four five six seven eight nine ten */\n" 1)
                    ("/*\n * intro\n *\n * second paragraph one two three four five six seven eight nine ten\n */\n" 4)))
      (dolist (column '(0 12 end))
        (with-temp-buffer
          (insert (car case))
          (funcall mode)
          (setq fill-column 30)
          (goto-char (point-min))
          (while (not (eobp))
            (put-text-property (point) (line-end-position) 'justification 'none)
            (forward-line))
          (goto-char (point-min))
          (forward-line (1- (cadr case)))
          (if (eq column 'end) (end-of-line) (forward-char column))
          (fill-paragraph)
          (should (equal (buffer-substring-no-properties (point-min) (point-max))
                         (car case))))))))

(ert-deftest sysml-mode-fills-a-comment-ragged-when-told-to-justify-as-none ()
  "A JUSTIFY of t fills a comment whose justification is none, ragged."
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (case '(("// second paragraph one two three four five six seven eight nine ten\n"
                     1
                     "// second paragraph one two\n// three four five six seven\n// eight nine ten\n")
                    ("part p; // second paragraph one two three four five six seven eight nine ten\n"
                     1
                     "part p; // second paragraph\n        // one two three four\n        // five six seven\n        // eight nine ten\n")
                    ("/* second paragraph one two three four five six seven eight nine ten */\n"
                     1
                     "/* second paragraph one two\n * three four five six seven\n * eight nine ten */\n")
                    ("/*\n * intro\n *\n * second paragraph one two three four five six seven eight nine ten\n */\n"
                     4
                     "/*\n * intro\n *\n * second paragraph one two\n * three four five six seven\n * eight nine ten\n */\n")))
      (dolist (property '(nil t))
        (with-temp-buffer
          (insert (car case))
          (funcall mode)
          (setq fill-column 30)
          (if property
              (put-text-property (point-min) (point-max) 'justification 'none)
            (setq-local default-justification 'none))
          (goto-char (point-min))
          (forward-line (1- (cadr case)))
          (end-of-line)
          (fill-paragraph t)
          (should (equal (buffer-substring-no-properties (point-min) (point-max))
                         (nth 2 case))))))))

(ert-deftest sysml-mode-justifies-line-notes-after-their-marker ()
  "Justifying a note alone on its line keeps its `//' and the space after it."
  (dolist (mode '(sysml-mode kerml-mode))
    (let ((text "    // one two three four five six seven eight nine ten eleven twelve\n"))
      (should (equal (sysml-test--filled-in mode text 1 26 'full)
                     (concat "    // one two  three four\n"
                             "    // five    six   seven\n"
                             "    // eight    nine   ten\n"
                             "    // eleven twelve\n")))
      (dolist (justify '(right center))
        (let ((filled (sysml-test--filled-in mode text 1 26 justify)))
          (dolist (line (split-string filled "\n" t))
            (should (string-prefix-p "    // " line)))
          ;; Filled again, the notes are the same.
          (should (equal (sysml-test--filled-in mode filled 1 26 justify) filled))))
      (should (equal (sysml-test--filled-in mode text 1 26 'right)
                     (concat "    //  one two three four\n"
                             "    //      five six seven\n"
                             "    //      eight nine ten\n"
                             "    //       eleven twelve\n"))))
    ;; The same holds for the lines below a trailing note.
    (let ((filled (concat "part p; //  note that is longer and goes\n"
                          "        // past the fill column for sure\n"
                          "        //      and some more words here\n")))
      (should (equal (sysml-test--filled-in
                      mode
                      "part p; // note that is longer and goes past the fill column for sure and some more words here\n"
                      1 40 'right)
                     filled))
      (dolist (line '(1 2 3))
        (should (equal (sysml-test--filled-in mode filled line 40 'right) filled))))
    ;; The gap after a list mark is not stretched.
    (should (equal (sysml-test--filled-in
                    mode
                    "part p; // - one two three and more words follow here and here\n"
                    1 40 'full)
                   (concat "part p; // - one  two   three  and  more\n"
                           "        //   words follow here and here\n")))))

(ert-deftest sysml-mode-separates-paragraphs-at-an-empty-trailing-line-note ()
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (before '("/* c */" "part p;"))
      (should (equal (sysml-test--filled-in
                      mode
                      (concat before " //\n        // one two three four five six seven eight\npart q;\n")
                      1 30)
                     (concat before " //
        // one two three four
        // five six seven
        // eight
part q;\n")))
      (should (equal (sysml-test--filled-in
                      mode (concat before " // \n        // one two\npart q;\n") 1 30)
                     (concat before " // \n        // one two\npart q;\n"))))
    ;; A line with only `//' does the same.
    (should (equal (sysml-test--filled-in
                    mode "//\n// one two three four five six seven eight\npart q;\n" 1 30)
                   "//\n// one two three four five six\n// seven eight\npart q;\n"))))

(ert-deftest sysml-mode-keeps-a-long-word-on-the-line-of-its-list-mark ()
  (dolist (mode '(sysml-mode kerml-mode))
    (dolist (before '("/* c */ " "part p; " ""))
      (should (equal (sysml-test--filled-in
                      mode (concat before "// - averyveryveryverylongword next\n") 1 20)
                     (concat before "// - averyveryveryverylongword\n"
                             (make-string (length before) ?\s) "//   next\n"))))))

(ert-deftest sysml-mode-hangs-a-list-item-of-a-line-note-after-a-comment ()
  (should (equal (sysml-test--filled
                  "/* c */ // - Install the package now\npart p;\n" "Install" 28)
                 "/* c */ // - Install the\n        //   package now\npart p;\n")))

(ert-deftest sysml-mode-keeps-the-first-word-of-a-line-note-after-a-comment ()
  (should (equal (sysml-test--filled
                  "/* a long comment before it */ // averyverylongword next\npart p;\n" "next" 30)
                 "/* a long comment before it */ // averyverylongword\n                               // next\npart p;\n")))

(ert-deftest sysml-mode-does-not-fill-a-representation-body ()
  (dolist (code '("part p {\n    rep l language \"alf\" /* x = 1; y = 2; z = x + y; w = z * 2; */\n}\n"
                  "part p {\n    language \"alf\"\n        /* x = 1; y = 2; z = x + y; w = z * 2; */\n}\n"
                  "part p {\n    language \"alf\" // note\n        /* x = 1; y = 2; z = x + y; w = z * 2; */\n}\n"
                  "part p {\n    language //* note */ \"alf\"\n        /* x = 1; y = 2; z = x + y; w = z * 2; */\n}\n"))
    (should (equal (sysml-test--filled code "y = 2" 30) code))))

(ert-deftest sysml-mode-fills-a-comment-after-a-representation-body ()
  (should (equal (sysml-test--filled
                  "rep language \"alf\" /* x = 1; */\n/* one two three four five */\n" "three" 20)
                 "rep language \"alf\" /* x = 1; */\n/* one two three\n * four five */\n")))

(ert-deftest sysml-mode-does-not-fill-code ()
  (let ((code "part def A {\n    attribute x : Real;\n    attribute y : Real;\n}\n"))
    (should (equal (sysml-test--filled code "attribute y" 30) code))))

(ert-deftest sysml-mode-fills-without-moving-point-off-its-text ()
  (dolist (case '(("part def A {\n    attribute x : Real;\n}\n" "x : Real;")
                  ("/* one\n * two three four five six */ part p;\n" "p;")))
    (with-temp-buffer
      (insert (car case))
      (sysml-mode)
      (setq fill-column 20)
      (goto-char (point-min))
      (search-forward (cadr case))
      (goto-char (match-beginning 0))
      (fill-paragraph)
      (should (equal (buffer-substring-no-properties (point) (line-end-position))
                     (cadr case))))))

(defun sysml-test--region-filled (text needle column)
  "Return TEXT after `fill-paragraph' on the region from NEEDLE to its end.
`fill-column' is COLUMN."
  (with-temp-buffer
    (insert text)
    (sysml-mode)
    (setq fill-column column)
    (transient-mark-mode)
    (goto-char (point-min))
    (search-forward needle)
    (push-mark (match-beginning 0) t t)
    (goto-char (point-max))
    (fill-paragraph nil t)
    (buffer-substring-no-properties (point-min) (point-max))))

(ert-deftest sysml-mode-fills-the-comments-of-a-region-alone ()
  (skip-unless (fboundp 'fill-region-as-paragraph-default))
  (should (equal (sysml-test--region-filled
                  "package P {
    /* The system shall normally be available to its users, except in exceptional
     * circumstances.
     *
     * A second paragraph that is long enough to wrap.
     */
    part def A {
        attribute x : Real; attribute y : Real; attribute z : Real;
        // a line note that is long and should be filled as a line comment
    }
    doc /* one two three four five six seven eight nine ten eleven */
    rep l language \"alf\" /* x = 1; y = 2; z = x + y; w = z * 2; v = w - 1; */
}
" "package" 40)
                 "package P {
    /* The system shall normally be
     * available to its users, except in
     * exceptional circumstances.
     *
     * A second paragraph that is long
     * enough to wrap.
     */
    part def A {
        attribute x : Real; attribute y : Real; attribute z : Real;
        // a line note that is long and
        // should be filled as a line
        // comment
    }
    doc /* one two three four five six
         * seven eight nine ten
         * eleven */
    rep l language \"alf\" /* x = 1; y = 2; z = x + y; w = z * 2; v = w - 1; */
}
")))

(ert-deftest sysml-mode-fills-every-comment-on-a-line-of-a-region ()
  (skip-unless (fboundp 'fill-region-as-paragraph-default))
  (should (equal (sysml-test--region-filled
                  "/* one two three four five */ part p; /* six seven eight nine ten */\npart q;\n"
                  "/*" 30)
                 "/* one two three four five */ part p; /* six
                                       * seven
                                       * eight
                                       * nine
                                       * ten */
part q;
")))

(ert-deftest sysml-mode-fills-a-region-from-inside-a-comment ()
  (skip-unless (fboundp 'fill-region-as-paragraph-default))
  (should (equal (sysml-test--region-filled
                  "part def A {
    /* first paragraph one two three four five six seven eight nine

       second paragraph one two three four five six seven eight nine */
    attribute x : Real; attribute y : Real; attribute z : Real;
}
" "second" 40)
                 "part def A {
    /* first paragraph one two three four five six seven eight nine

       second paragraph one two three
       four five six seven eight nine */
    attribute x : Real; attribute y : Real; attribute z : Real;
}
")))

(ert-deftest sysml-mode-fills-a-line-note-alone-among-other-comments ()
  (skip-unless (fboundp 'fill-region-as-paragraph-default))
  (should (equal (sysml-test--region-filled
                  "/* intro */ part LongComponentName; // a long note to wrap\n" "/*" 50)
                 "/* intro */ part LongComponentName; // a long note
                                    // to wrap
"))
  (should (equal (sysml-test--region-filled
                  "// Intro one two three four five six seven eight\n//* alpha beta\n   gamma */\npart p;\n"
                  "//" 30)
                 "// Intro one two three four
// five six seven eight
//* alpha beta gamma */
part p;
")))

(ert-deftest sysml-mode-does-not-fill-a-representation-body-after-notes ()
  (skip-unless (fboundp 'fill-region-as-paragraph-default))
  (let ((code "part p {
    rep language // a note
        //* a note */ \"python\"
    // Embedded Python
    /* x = 1
       y = 2 */
}
"))
    (should (equal (sysml-test--region-filled code "part" 40) code)))
  (should (equal (sysml-test--region-filled
                  "rep language \"alf\" //* one two three four five six */\n    /* x = 1; y = 2; z = 3; */\n"
                  "rep" 30)
                 "rep language \"alf\" //* one two
                     * three
                     * four
                     * five
                     * six */
    /* x = 1; y = 2; z = 3; */
")))

(ert-deftest sysml-mode-fills-every-comment-of-a-region-after-one-shrinks ()
  (skip-unless (fboundp 'fill-region-as-paragraph-default))
  (should (equal (with-temp-buffer
                   (insert "/* Alpha\n * beta\n * gamma\n * delta\n * epsilon */\n\n"
                           "/* a second comment with enough words to wrap */\n")
                   (sysml-mode)
                   (setq fill-column 30)
                   (fill-region (point-min) (point-max))
                   (buffer-substring-no-properties (point-min) (point-max)))
                 "/* Alpha beta gamma delta
 * epsilon */

/* a second comment with
 * enough words to wrap */
")))

(ert-deftest sysml-mode-fills-touching-comments-once ()
  (skip-unless (fboundp 'fill-region-as-paragraph-default))
  (with-temp-buffer
    (insert "/* one two three four five six *//* seven eight nine ten eleven */\n")
    (sysml-mode)
    (setq fill-column 30)
    (fill-region (point-min) (point-max))
    (let ((filled (buffer-string)))
      (fill-region (point-min) (point-max))
      (should (equal (buffer-string) filled)))))

;;;; Running elements

(ert-deftest sysml-mode-run-names-the-check ()
  (dolist (case '(("action" . "-action") ("state" . "-state") ("calc" . "-calc")
                  ("constraint" . "-constraint") ("requirement" . "-requirement")))
    (let (started)
      (cl-letf (((symbol-function 'save-some-buffers) #'ignore)
                ((symbol-function 'compilation-start)
                 (lambda (command &rest _) (setq started (list command default-directory)))))
        (sysml-run-element (car case) "Demo::X" (list temporary-file-directory) "/bin/sysml"))
      (should (equal (car started)
                     (mapconcat #'shell-quote-argument
                                (list "/bin/sysml" (cdr case) "Demo::X" temporary-file-directory) " ")))
      (should (equal (cadr started) (file-name-as-directory temporary-file-directory))))))

(ert-deftest sysml-mode-run-refuses-what-sysml-cannot-run ()
  (let (started)
    (cl-letf (((symbol-function 'save-some-buffers) #'ignore)
              ((symbol-function 'compilation-start) (lambda (&rest _) (setq started t))))
      (dolist (case '(("part" "Demo::X" ("/ws") "/bin/sysml")
                      ("action" "" ("/ws") "/bin/sysml")
                      ("action" nil ("/ws") "/bin/sysml")
                      ("action" "Demo::X" nil "/bin/sysml")
                      ;; The tool was not found.
                      ("action" "Demo::X" ("/ws") nil)))
        (should-error (apply #'sysml-run-element case) :type 'user-error)))
    (should-not started)))

(ert-deftest sysml-mode-run-paths-are-every-folder-when-one-holds-the-file ()
  (let ((folders '("/ws/" "/other")))
    ;; The server indexes every root together, so a run loads them all.
    (should (equal (sysml-run-paths "/ws/sub/m.sysml" folders) folders))
    (should (equal (sysml-run-paths "/other/m.sysml" folders) folders))
    (should (equal (sysml-run-paths "/elsewhere/m.sysml" folders) '("/elsewhere/m.sysml")))
    ;; A folder holds what lies under it, not a sibling sharing its prefix.
    (should (equal (sysml-run-paths "/otherwise/m.sysml" folders) '("/otherwise/m.sysml")))
    (should (equal (sysml-run-paths "/ws/m.sysml" nil) '("/ws/m.sysml")))))

;;;; Project builds

(defmacro sysml-test--with-project-build (root &rest body)
  "Run BODY with ROOT bound to a new project holding `bin/sysml-lsp' and `bin/sysml'.
No answer is on record for it, and nothing else names a server or tool."
  (declare (indent 1))
  `(let* ((,root (file-name-as-directory (make-temp-file "proj" t)))
          (sysml-project-builds nil)
          (sysml-project-builds-file (expand-file-name "answers/builds.eld" ,root))
          (sysml--project-build-answers nil)
          (sysml-lsp-server-path nil)
          (exec-path nil))
     (unwind-protect
         (progn
           (make-directory (expand-file-name "bin" ,root))
           (dolist (f '("bin/sysml-lsp" "bin/sysml"))
             (write-region "" nil (expand-file-name f ,root))
             (set-file-modes (expand-file-name f ,root) #o755))
           ,@body)
       (delete-directory ,root t))))

(defmacro sysml-test--answering (answer asked saved &rest body)
  "Run BODY as an interactive session whose user answers ANSWER to a question.
ASKED is bound to the questions put, newest first.  SAVED is a function
returning the answers `sysml-project-builds-file' holds for later
sessions.  Nothing may be saved through Custom, whose file holds the
user's other settings."
  (declare (indent 3))
  `(let ((noninteractive nil) ,asked)
     (cl-letf (((symbol-function 'y-or-n-p)
                (lambda (prompt) (push prompt ,asked) ,answer))
               ((symbol-function 'customize-save-variable)
                (lambda (&rest _) (ert-fail "saved through Custom")))
               ((symbol-function 'custom-save-all)
                (lambda (&rest _) (ert-fail "saved through Custom"))))
       (cl-flet ((,saved () (sysml-test--saved-builds)))
         ,@body))))

(defun sysml-test--saved-builds ()
  "Return the answers `sysml-project-builds-file' holds, or nil when it is absent."
  (when (file-exists-p sysml-project-builds-file)
    (with-temp-buffer
      (insert-file-contents sysml-project-builds-file)
      (read (current-buffer)))))

(ert-deftest sysml-mode-asks-once-before-running-a-project-build ()
  (sysml-test--with-project-build root
    (sysml-test--answering t asked saved
      (should (equal (sysml--find-server root) (expand-file-name "bin/sysml-lsp" root)))
      (should (equal (sysml-find-tool nil root) (expand-file-name "bin/sysml" root)))
      (should (equal (sysml--find-server root) (expand-file-name "bin/sysml-lsp" root)))
      (should (= (length asked) 1))
      (should (string-search root (car asked)))
      (should (equal (saved) (list (cons root t))))
      (should-not sysml-project-builds))))

(ert-deftest sysml-mode-remembers-a-refused-project-build ()
  (sysml-test--with-project-build root
    (sysml-test--answering nil asked saved
      (should-not (sysml--find-server root))
      (should-not (sysml-find-tool nil root))
      (should-not (sysml--find-server root))
      (should (= (length asked) 1))
      (should (equal (saved) (list (cons root nil)))))))

(ert-deftest sysml-mode-keeps-an-answer-it-cannot-save-for-the-session ()
  (sysml-test--with-project-build root
    ;; A file stands where the directory of the answers would be made.
    (write-region "" nil (expand-file-name "answers" root))
    (sysml-test--answering t asked saved
      (should (sysml--find-server root))
      (should (sysml-find-tool nil root))
      (should (= (length asked) 1))
      (should-not (saved)))))

(ert-deftest sysml-mode-keeps-the-answers-another-session-saved ()
  (sysml-test--with-project-build root
    (sysml-test--answering t asked saved
      (should (sysml--find-server root))
      ;; Another Emacs answers for its own checkouts after this one read the file.
      (make-directory (file-name-directory sysml-project-builds-file) t)
      (write-region (prin1-to-string (list '("/other/a/" . t) (cons root t) '("/other/b/" . nil)))
                    nil sysml-project-builds-file)
      (let ((second (file-name-as-directory (make-temp-file "proj" t))))
        (unwind-protect
            (progn
              (make-directory (expand-file-name "bin" second))
              (write-region "" nil (expand-file-name "bin/sysml-lsp" second))
              (set-file-modes (expand-file-name "bin/sysml-lsp" second) #o755)
              (should (sysml--find-server second))
              (should (= (length asked) 2))
              (should (equal (sort (saved) (lambda (a b) (string< (car a) (car b))))
                             (sort (list '("/other/a/" . t) '("/other/b/" . nil)
                                         (cons root t) (cons second t))
                                   (lambda (a b) (string< (car a) (car b)))))))
          (delete-directory second t))))))

(defun sysml-test--after-reading-saved-builds (function)
  "Return advice calling FUNCTION once a save has read the answers file."
  (lambda (read &rest args)
    (prog1 (apply read args)
      (funcall function))))

(ert-deftest sysml-mode-keeps-an-answer-saved-while-it-saves-another ()
  ;; Another Emacs saves between this one's read of the file and its rename.
  (sysml-test--with-project-build root
    (make-directory (file-name-directory sysml-project-builds-file) t)
    (let* ((sysml--project-builds-lock-wait 30)
           (ready nil)
           (other (make-process
                   :name "sysml-test-saver" :noquery t :connection-type 'pipe
                   :filter (lambda (_process output)
                             (when (string-search "saving" output) (setq ready t)))
                   :command
                   (list (expand-file-name invocation-name invocation-directory)
                         "-Q" "--batch" "-L" (file-name-directory (locate-library "sysml-mode"))
                         "-l" "sysml-mode" "--eval"
                         (prin1-to-string
                          `(let ((sysml-project-builds-file ,sysml-project-builds-file)
                                 (sysml--project-builds-lock-wait 30))
                             (message "saving")
                             (sysml--save-project-build "/other/" nil))))))
           (advice (sysml-test--after-reading-saved-builds
                    (lambda ()
                      (while (and (not ready) (process-live-p other))
                        (accept-process-output other 0.05))
                      ;; Long enough for the other to save, were nothing to hold it back.
                      (with-timeout (2)
                        (while (process-live-p other)
                          (accept-process-output other 0.05)))))))
      (unwind-protect
          (progn
            (advice-add 'sysml--saved-project-builds :around advice)
            (unwind-protect
                (sysml--save-project-build root t)
              (advice-remove 'sysml--saved-project-builds advice))
            (with-timeout (30)
              (while (process-live-p other)
                (accept-process-output other 0.05)))
            (should (equal (process-exit-status other) 0))
            (should (equal (sort (sysml-test--saved-builds)
                                 (lambda (a b) (string< (car a) (car b))))
                           (sort (list '("/other/" . nil) (cons root t))
                                 (lambda (a b) (string< (car a) (car b))))))
            (should-not (file-exists-p (concat sysml-project-builds-file ".lock"))))
        (when (process-live-p other)
          (delete-process other))))))

(ert-deftest sysml-mode-takes-over-the-lock-of-a-session-that-died ()
  (sysml-test--with-project-build root
    (make-directory (file-name-directory sysml-project-builds-file) t)
    (let ((sysml--project-builds-lock-wait 0.2)
          (lock (concat sysml-project-builds-file ".lock")))
      (write-region "elsewhere 1 0 0" nil lock)
      (sysml--save-project-build root t)
      (should (equal (sysml-test--saved-builds) (list (cons root t))))
      (should-not (file-exists-p lock)))))

(ert-deftest sysml-mode-leaves-a-lock-taken-since-its-holder-was-judged-dead ()
  ;; Two savers take over a dead session's lock at once, and the first holds it now.
  (sysml-test--with-project-build root
    (make-directory (file-name-directory sysml-project-builds-file) t)
    (let ((lock (concat sysml-project-builds-file ".lock")))
      (write-region "the first saver" nil lock)
      (sysml--take-over-project-builds-lock lock "elsewhere 1 0 0")
      (should (equal (sysml--project-builds-lock-holder lock) "the first saver"))
      (should (equal (directory-files (file-name-directory lock) nil "builds")
                     '("builds.eld.lock")))
      (sysml--take-over-project-builds-lock lock "the first saver")
      (should-not (directory-files (file-name-directory lock) nil "builds")))))

(ert-deftest sysml-mode-gives-up-on-a-lock-that-keeps-changing-hands ()
  (sysml-test--with-project-build root
    (make-directory (file-name-directory sysml-project-builds-file) t)
    (let ((sysml--project-builds-lock-wait 0.1)
          (lock (concat sysml-project-builds-file ".lock"))
          (holders 0))
      (write-region "0" nil lock)
      (cl-letf (((symbol-function 'sleep-for)
                 (lambda (&rest _)
                   (write-region (number-to-string (cl-incf holders)) nil lock))))
        (sysml-test--answering t asked saved
          (should (sysml--find-server root))
          (should (sysml--find-server root))
          (should (= (length asked) 1))
          (should-not (saved))
          (should (file-exists-p lock)))))))

(ert-deftest sysml-mode-leaves-the-answers-of-a-session-that-took-over-its-lock ()
  (sysml-test--with-project-build root
    (make-directory (file-name-directory sysml-project-builds-file) t)
    (write-region (prin1-to-string (list '("/other/" . t))) nil sysml-project-builds-file)
    (let* ((lock (concat sysml-project-builds-file ".lock"))
           (advice (sysml-test--after-reading-saved-builds
                    (lambda () (write-region "elsewhere 1 0 0" nil lock)))))
      (advice-add 'sysml--saved-project-builds :around advice)
      (unwind-protect
          (should-error (sysml--save-project-build root t))
        (advice-remove 'sysml--saved-project-builds advice))
      (should (equal (sysml-test--saved-builds) (list '("/other/" . t))))
      (should (file-exists-p lock))
      (should (equal (directory-files (file-name-directory lock) nil "builds")
                     '("builds.eld" "builds.eld.lock"))))))

(ert-deftest sysml-mode-frees-the-lock-when-a-save-fails ()
  (sysml-test--with-project-build root
    (make-directory (file-name-directory sysml-project-builds-file) t)
    (write-region "(not . answers)" nil sysml-project-builds-file)
    (should-error (sysml--save-project-build root t))
    (should (equal (directory-files (file-name-directory sysml-project-builds-file) nil "builds")
                   '("builds.eld")))))

(ert-deftest sysml-mode-sees-an-answer-another-session-changed ()
  (sysml-test--with-project-build root
    (sysml-test--answering t asked saved
      (should (sysml--find-server root))
      (write-region (prin1-to-string (list (cons root nil))) nil sysml-project-builds-file)
      (should-not (sysml--find-server root))
      (should (= (length asked) 1)))))

(ert-deftest sysml-mode-leaves-answers-it-cannot-read-alone ()
  (sysml-test--with-project-build root
    (make-directory (file-name-directory sysml-project-builds-file) t)
    (write-region "((\"/other/a/\" . t" nil sysml-project-builds-file)
    (sysml-test--answering t asked saved
      (should (sysml--find-server root))
      (should (sysml-find-tool nil root))
      (should (= (length asked) 1))
      (should (equal (with-temp-buffer
                       (insert-file-contents sysml-project-builds-file)
                       (buffer-string))
                     "((\"/other/a/\" . t")))))

(ert-deftest sysml-mode-puts-the-option-before-a-saved-answer ()
  (sysml-test--with-project-build root
    (dolist (answer '(t nil))
      (make-directory (file-name-directory sysml-project-builds-file) t)
      (write-region (prin1-to-string (list (cons root (not answer)))) nil
                    sysml-project-builds-file)
      (let ((sysml-project-builds (list (cons root answer))))
        (sysml-test--answering (not answer) asked saved
          (should (eq (and (sysml--find-server root) t) answer))
          (should-not asked)
          (should (equal (saved) (list (cons root (not answer))))))))))

(ert-deftest sysml-mode-refuses-a-project-build-it-cannot-ask-about ()
  (sysml-test--with-project-build root
    (let ((noninteractive t))
      (cl-letf (((symbol-function 'y-or-n-p)
                 (lambda (&rest _) (ert-fail "asked in a batch session"))))
        (should-not (sysml--find-server root))
        (should-not (sysml-find-tool nil root))
        (should-not sysml-project-builds)))))

(ert-deftest sysml-mode-runs-a-project-build-allowed-earlier ()
  (sysml-test--with-project-build root
    ;; The answer is on record under the root however the caller spells it.
    (let ((sysml-project-builds (list (cons root t))))
      (should (equal (sysml--find-server (directory-file-name root))
                     (expand-file-name "bin/sysml-lsp" root)))
      (should (equal (sysml-find-tool nil root) (expand-file-name "bin/sysml" root))))))

(ert-deftest sysml-mode-asks-nothing-without-a-project-build ()
  (let ((root (file-name-as-directory (make-temp-file "proj" t)))
        (sysml-project-builds nil)
        (sysml-lsp-server-path nil)
        (exec-path nil))
    (unwind-protect
        (sysml-test--answering t asked saved
          (should-not (sysml--find-server root))
          (should-not (sysml-find-tool nil root))
          (should-not asked)
          (should-not (saved)))
      (delete-directory root t))))

(ert-deftest sysml-mode-asks-nothing-when-a-server-is-configured ()
  (sysml-test--with-project-build root
    (let ((sysml-lsp-server-path (expand-file-name "bin/sysml-lsp" root)))
      (sysml-test--answering t asked saved
        (should (equal (sysml--find-server root) sysml-lsp-server-path))
        (should-not asked)
        (should-not (saved))))))

(ert-deftest sysml-mode-keeps-answers-apart-by-checkout ()
  ;; A checkout on another host is another checkout, under its full name.
  (let* ((root "/work/model/")
         (remote (concat "/ssh:host:" root))
         (sysml-project-builds (list (cons remote nil) (cons root t))))
    (should (sysml--project-build-allowed-p root))
    (should-not (sysml--project-build-allowed-p remote))))

(ert-deftest sysml-mode-finds-an-answer-recorded-without-the-trailing-slash ()
  (sysml-test--with-project-build root
    (dolist (answer '(t nil))
      (let ((sysml-project-builds (list (cons (directory-file-name root) answer))))
        (sysml-test--answering (not answer) asked saved
          (should (equal (sysml--find-server root)
                         (and answer (expand-file-name "bin/sysml-lsp" root))))
          (should (equal (sysml-find-tool nil root)
                         (and answer (expand-file-name "bin/sysml" root))))
          (should-not asked)
          (should-not (saved)))))))

(ert-deftest sysml-mode-finds-a-remote-answer-recorded-without-the-trailing-slash ()
  (dolist (answer '(t nil))
    (let ((sysml-project-builds (list (cons "/ssh:host:/work/model" answer)
                                      (cons "/work/model" (not answer)))))
      (sysml-test--answering (not answer) asked saved
        (should (eq (sysml--project-build-allowed-p "/ssh:host:/work/model/") answer))
        (should (eq (sysml--project-build-allowed-p "/work/model/") (not answer)))
        (should-not asked)
        (should-not (saved))))))

(ert-deftest sysml-mode-names-the-build-it-may-not-run-when-no-server-is-found ()
  (sysml-test--with-project-build root
    ;; Never asked about in a batch session, and refused earlier.
    (dolist (sysml-project-builds (list nil (list (cons root nil))))
      (let* ((noninteractive t)
             (message (cadr (should-error (sysml--server-command root) :type 'user-error))))
        (should (string-search (expand-file-name "bin/" root) message))
        (should (string-search "not allowed" message))
        (should (string-search "sysml-project-builds" message))))))

(ert-deftest sysml-mode-names-no-build-when-the-project-holds-none ()
  (let ((root (file-name-as-directory (make-temp-file "proj" t)))
        (sysml-project-builds nil)
        (sysml-lsp-server-path nil)
        (exec-path nil)
        (noninteractive t))
    (unwind-protect
        (let ((message (cadr (should-error (sysml--server-command root) :type 'user-error))))
          (should-not (string-search "sysml-project-builds" message))
          (should (string-search "make build" message)))
      (delete-directory root t))))

(ert-deftest sysml-mode-says-when-it-passes-over-a-build-for-exec-path ()
  (sysml-test--with-project-build root
    (let* ((elsewhere (file-name-as-directory (make-temp-file "path" t)))
           (exec-path (list elsewhere))
           (noninteractive t))
      (unwind-protect
          (progn
            (dolist (f '("sysml-lsp" "sysml"))
              (write-region "" nil (expand-file-name f elsewhere))
              (set-file-modes (expand-file-name f elsewhere) #o755))
            (dolist (case `((,(lambda () (sysml--find-server root)) "sysml-lsp")
                            (,(lambda () (sysml-find-tool nil root)) "sysml")))
              (ert-with-message-capture said
                (should (equal (funcall (car case)) (expand-file-name (cadr case) elsewhere)))
                (should (string-search (expand-file-name (concat "bin/" (cadr case)) root) said))
                (should (string-search (expand-file-name (cadr case) elsewhere) said))
                (should (string-search "sysml-project-builds" said))
                (should (= (length (split-string said "\n" t)) 1)))
              ;; Nothing was passed over when the build may be run.
              (let ((sysml-project-builds (list (cons root t))))
                (ert-with-message-capture said
                  (should (equal (funcall (car case))
                                 (expand-file-name (concat "bin/" (cadr case)) root)))
                  (should (string-empty-p said))))))
        (delete-directory elsewhere t)))))

(ert-deftest sysml-mode-says-nothing-of-builds-when-the-project-holds-none ()
  (let* ((root (file-name-as-directory (make-temp-file "proj" t)))
         (sysml-project-builds nil)
         (sysml-lsp-server-path nil)
         (exec-path (list root))
         (noninteractive t))
    (unwind-protect
        (progn
          (write-region "" nil (expand-file-name "sysml-lsp" root))
          (set-file-modes (expand-file-name "sysml-lsp" root) #o755)
          (ert-with-message-capture said
            (should (sysml--find-server root))
            (should (string-empty-p said))))
      (delete-directory root t))))

(ert-deftest sysml-mode-names-the-build-it-may-not-run-when-no-tool-is-found ()
  (sysml-test--with-project-build root
    (let* ((noninteractive t)
           (file (expand-file-name "m.sysml" root))
           (message (cadr (should-error
                           (sysml-run-element "action" "P::a" (list file)
                                              (sysml-find-tool nil root) root)
                           :type 'user-error))))
      (should (string-search (expand-file-name "bin/" root) message))
      (should (string-search "not allowed" message))
      (should (string-search "sysml-project-builds" message)))))

(ert-deftest sysml-mode-finds-the-tool-beside-the-server-then-in-the-project ()
  (let* ((root (file-name-as-directory (make-temp-file "root" t)))
         (beside (file-name-as-directory (make-temp-file "bin" t)))
         (sysml-project-builds (list (cons root t)))
         (exec-path nil))
    (unwind-protect
        (progn
          (make-directory (expand-file-name "bin" root))
          (should-not (sysml-find-tool (expand-file-name "sysml-lsp" beside) root))
          (dolist (f (list (expand-file-name "bin/sysml" root)))
            (write-region "" nil f)
            (set-file-modes f #o755))
          (should (equal (sysml-find-tool (expand-file-name "sysml-lsp" beside) root)
                         (expand-file-name "bin/sysml" root)))
          (should (equal (sysml-find-tool nil root) (expand-file-name "bin/sysml" root)))
          (write-region "" nil (expand-file-name "sysml" beside))
          (set-file-modes (expand-file-name "sysml" beside) #o755)
          (should (equal (sysml-find-tool (expand-file-name "sysml-lsp" beside) root)
                         (expand-file-name "sysml" beside)))
          (let ((exec-path (list beside)))
            (should (equal (sysml-find-tool nil nil) (expand-file-name "sysml" beside)))))
      (delete-directory root t)
      (delete-directory beside t))))

;;;; Running on another host

(ert-deftest sysml-mode-finds-the-tool-on-the-host-of-a-remote-directory ()
  (sysml-test--with-remote-host root path
    (let ((tool (expand-file-name "sysml" path))
          (default-directory root)
          (exec-path nil))
      (sysml-test--executable tool)
      ;; On that host's `exec-path', named as the host names it.
      (should (equal (sysml-find-tool nil nil t) tool))
      (should-not (sysml-find-tool nil nil))
      ;; Beside a server the host names, which is where Emacs must look.
      (cl-letf (((symbol-function 'executable-find) #'ignore))
        (should (equal (sysml-find-tool (expand-file-name "sysml-lsp" path) nil t)
                       (concat (file-remote-p root) tool))))
      ;; In the remote project's own build.
      (let ((build (expand-file-name "bin/sysml" root))
            (sysml-project-builds (list (cons root t))))
        (sysml-test--executable build)
        (should (equal (sysml-find-tool nil root t) build))))))

(ert-deftest sysml-mode-checks-a-configured-server-on-the-host-it-runs-on ()
  (sysml-test--with-remote-host root path
    (let* ((default-directory root)
           (sysml-lsp-server-path (expand-file-name "sysml-lsp" path))
           (checked nil))
      (sysml-test--executable sysml-lsp-server-path)
      (cl-letf* ((executable-p (symbol-function 'file-executable-p))
                 ((symbol-function 'file-executable-p)
                  (lambda (file) (push file checked) (funcall executable-p file))))
        (should (equal (sysml--find-server nil t) sysml-lsp-server-path))
        (should (equal checked (list (concat (file-remote-p root) sysml-lsp-server-path))))))))

(ert-deftest sysml-mode-names-a-configured-server-of-a-home-directory-in-full ()
  (sysml-test--with-remote-host root _path
    (let ((default-directory root)
          (sysml-lsp-server-path "~/bin/sysml-lsp"))
      (cl-letf (((symbol-function 'file-executable-p) #'always))
        (let ((server (sysml--find-server nil t)))
          (should (file-name-absolute-p server))
          (should-not (string-prefix-p "~" server))
          (should (equal server
                         (file-local-name
                          (expand-file-name (concat (file-remote-p root)
                                                    sysml-lsp-server-path))))))))
    ;; On this machine the name is left as it was written.
    (let ((sysml-lsp-server-path "~/bin/sysml-lsp"))
      (cl-letf (((symbol-function 'file-executable-p) #'always))
        (should (equal (sysml--find-server nil t) sysml-lsp-server-path))))))

(ert-deftest sysml-mode-does-not-find-an-executable-in-a-remote-directory-itself ()
  (sysml-test--with-remote-host root path
    (let ((default-directory root)
          (sysml-lsp-server-path nil)
          (exec-path nil))
      (dolist (f '("sysml-lsp" "sysml"))
        (sysml-test--executable (expand-file-name f root)))
      (should-not (sysml--find-server root t))
      (should-not (sysml-find-tool nil root t))
      ;; Nor when that host's path holds no other directory.
      (cl-letf (((symbol-function 'exec-path)
                 (lambda () (list (file-local-name root)))))
        (should-not (sysml--find-server root t))
        (should-not (sysml-find-tool nil root t)))
      ;; Written under its remote name, so that TRAMP forgets it was not there.
      (sysml-test--executable (concat (file-remote-p root) (expand-file-name "sysml" path)))
      (should (equal (sysml-find-tool nil root t) (expand-file-name "sysml" path))))))

;; Emacs on Windows names its own executables with `.exe', which a host
;; reached over TRAMP does not.
(ert-deftest sysml-mode-names-an-executable-as-its-host-does ()
  (sysml-test--with-remote-host root path
    (let* ((host (file-remote-p root))
           (local (file-name-as-directory (make-temp-file "local" t)))
           (default-directory root)
           (sysml-lsp-server-path nil)
           (sysml-project-builds (list (cons root t) (cons local t))))
      (unwind-protect
          (progn
            (dolist (f '("sysml-lsp" "sysml"))
              (sysml-test--executable (expand-file-name f path))
              (sysml-test--executable (expand-file-name (concat "bin/" f) root))
              (sysml-test--executable (expand-file-name (concat "bin/" f ".exe") local)))
            (let ((sysml--executable-suffix ".exe")
                  (exec-suffixes '(".exe" ""))
                  (exec-path nil))
              ;; On the path of the other host, and beside the server there.
              (should (equal (sysml--find-server nil t) (expand-file-name "sysml-lsp" path)))
              (should (equal (sysml-find-tool nil nil t) (expand-file-name "sysml" path)))
              (should (equal (sysml-find-tool (expand-file-name "sysml-lsp" path) nil t)
                             (concat host (expand-file-name "sysml" path))))
              ;; A build of the other host, and one of this machine.
              (should (equal (sysml--find-server root t)
                             (expand-file-name "bin/sysml-lsp" root)))
              (should (equal (sysml-find-tool nil root t)
                             (expand-file-name "bin/sysml" root)))
              (let ((default-directory local))
                (should (equal (sysml--find-server local)
                               (expand-file-name "bin/sysml-lsp.exe" local)))
                (should (equal (sysml-find-tool nil local)
                               (expand-file-name "bin/sysml.exe" local)))
                (should (equal (sysml-find-tool (expand-file-name "bin/sysml-lsp.exe" local)
                                                nil)
                               (expand-file-name "bin/sysml.exe" local))))))
        (delete-directory local t)))))

(ert-deftest sysml-mode-run-paths-are-those-of-the-host-of-the-file ()
  (let ((file "/sysmlmock:far:/work/a/m.sysml"))
    (should (equal (sysml-run-paths file '("/work/a" "/sysmlmock:far:/work/a"
                                           "/sysmlmock:other:/work/b" "/sysmlmock:far:/lib"))
                   '("/sysmlmock:far:/work/a" "/sysmlmock:far:/lib")))
    ;; The same directory of this machine does not hold a file of that host.
    (should (equal (sysml-run-paths file '("/work/a")) (list file)))
    (should (equal (sysml-run-paths "/work/a/m.sysml" '("/work/a" "/sysmlmock:far:/work/a"))
                   '("/work/a")))))

(ert-deftest sysml-mode-run-paths-keep-a-folder-reached-by-another-method ()
  ;; `scp' and `ssh' log in with the same command: the same account of a
  ;; host, which is run on under the name of the file.
  (require 'tramp)
  (let ((file "/ssh:far:/work/a/m.sysml")
        ;; The same program given another argument may reach another machine.
        (tramp-methods (cons '("sshelsewhere"
                               (tramp-login-program "ssh")
                               (tramp-login-args (("-F" "elsewhere") ("%h")))
                               (tramp-remote-shell "/bin/sh")
                               (tramp-remote-shell-args ("-c")))
                             tramp-methods)))
    (should (equal (sysml-run-paths file '("/ssh:far:/work/a" "/scp:far:/lib"
                                           "/scp:other:/lib" "/scp:someone@far:/lib"
                                           "/sudo:far:/lib" "/sshelsewhere:far:/lib"))
                   '("/ssh:far:/work/a" "/ssh:far:/lib")))
    (should (equal (sysml-run-paths file '("/sshelsewhere:far:/work/a" "/scp:far:/work"))
                   '("/ssh:far:/work")))
    ;; `sshx' differs from `ssh' in the terminal and the shell it asks for only.
    (should (equal (sysml-run-paths file '("/ssh:far:/work/a" "/sshx:far:/lib"
                                           "/scpx:far:/more" "/sshx:other:/lib"))
                   '("/ssh:far:/work/a" "/ssh:far:/lib" "/ssh:far:/more")))))

(defmacro sysml-test--with-ssh-config (config &rest body)
  "Run BODY with the methods `sysmlssh' and `sysmlscp' reading the ssh CONFIG.
It is skipped where `ssh' cannot say how it would log in."
  (declare (indent 1))
  `(let* ((file (make-temp-file "ssh-config" nil nil ,config))
          (method `((tramp-login-program "ssh")
                    (tramp-login-args (("-F" ,file) ("-l" "%u") ("-p" "%p") ("%h")))
                    (tramp-remote-shell "/bin/sh")
                    (tramp-remote-shell-args ("-c")))))
     (require 'tramp)
     (unwind-protect
         (let ((tramp-methods `(("sysmlssh" ,@method) ("sysmlscp" ,@method)
                                ,@tramp-methods)))
           (skip-unless (eq 0 (ignore-errors
                                (call-process "ssh" nil nil nil "-F" file "-G" "far"))))
           ,@body)
       (delete-file file))))

(ert-deftest sysml-mode-run-paths-match-the-user-ssh-would-log-in ()
  ;; No connection is open: the configuration of `ssh' names the account.
  (sysml-test--with-ssh-config "Host far\n  User root\n"
    (should (equal (sysml-run-paths "/sysmlssh:far:/work/a/m.sysml"
                                    '("/sysmlssh:far:/work/a" "/sysmlscp:root@far:/lib"
                                      "/sysmlscp:someone@far:/more"))
                   '("/sysmlssh:far:/work/a" "/sysmlssh:far:/lib")))
    (should (equal (sysml-run-paths "/sysmlssh:root@far:/work/a/m.sysml"
                                    '("/sysmlssh:root@far:/work/a" "/sysmlscp:far:/lib"))
                   '("/sysmlssh:root@far:/work/a" "/sysmlssh:root@far:/lib")))))

(ert-deftest sysml-mode-run-paths-match-the-port-ssh-would-reach ()
  ;; The configuration of `ssh' gives the port of a name that has none.
  (sysml-test--with-ssh-config "Host far\n  Port 2222\n"
    (should (equal (sysml-run-paths "/sysmlssh:far:/work/a/m.sysml"
                                    '("/sysmlssh:far:/work/a" "/sysmlscp:far#2222:/lib"
                                      "/sysmlscp:far#22:/more"))
                   '("/sysmlssh:far:/work/a" "/sysmlssh:far:/lib")))
    (should (equal (sysml-run-paths "/sysmlssh:far#22:/work/a/m.sysml"
                                    '("/sysmlssh:far#22:/work/a" "/sysmlscp:far:/lib"))
                   '("/sysmlssh:far#22:/work/a")))))

(ert-deftest sysml-mode-run-paths-leave-out-an-alias-another-method-sends-elsewhere ()
  ;; Two methods of `ssh' whose arguments send one alias to two machines.
  (sysml-test--with-ssh-config "Host far\n  HostName one.example\n"
    (let* ((elsewhere (make-temp-file "ssh-config" nil nil
                                      "Host far\n  HostName two.example\n"))
           (tramp-methods
            `(("sysmlelsewhere"
               (tramp-login-program "ssh")
               (tramp-login-args (("-F" ,elsewhere) ("-l" "%u") ("-p" "%p") ("%h")))
               (tramp-remote-shell "/bin/sh")
               (tramp-remote-shell-args ("-c")))
              ,@tramp-methods)))
      (unwind-protect
          (progn
            (should (equal (sysml-run-paths "/sysmlssh:far:/work/a/m.sysml"
                                            '("/sysmlssh:far:/work/a" "/sysmlscp:far:/lib"
                                              "/sysmlelsewhere:far:/more"))
                           '("/sysmlssh:far:/work/a" "/sysmlssh:far:/lib")))
            ;; The run is on the host of the model, whichever folder is last.
            (should (equal (sysml-run-paths "/sysmlelsewhere:far:/work/a/m.sysml"
                                            '("/sysmlelsewhere:far:/work/a"
                                              "/sysmlssh:far:/lib"))
                           '("/sysmlelsewhere:far:/work/a"))))
        (delete-file elsewhere)))))

;; Stands for `tramp-get-remote-uid': the test account may have no name.
(defun sysml-test--remote-uid (_vec _id-format) "someone")

(ert-deftest sysml-mode-run-paths-keep-a-folder-naming-the-default-port ()
  ;; `ssh' reaches port 22 when the file name gives none.
  (require 'tramp)
  (let ((file "/ssh:far:/work/a/m.sysml"))
    (should (equal (sysml-run-paths file '("/ssh:far:/work/a" "/ssh:far#22:/lib"
                                           "/scp:far#22:/more" "/ssh:far#2222:/lib"))
                   '("/ssh:far:/work/a" "/ssh:far:/lib" "/ssh:far:/more")))
    (should (equal (sysml-run-paths "/ssh:far#22:/work/a/m.sysml"
                                    '("/ssh:far#22:/work/a" "/scp:far:/lib"))
                   '("/ssh:far#22:/work/a" "/ssh:far#22:/lib")))
    ;; No port is known for a method that logs in with another program.
    (should-not (sysml--same-host-p "/sudo:far:/lib" "/sudo:far#22:/lib"))))

(ert-deftest sysml-mode-run-paths-keep-a-folder-naming-the-account-logged-in ()
  ;; A file name that gives no user is of the account its connection logged in.
  (sysml-test--with-remote-host root _path
    (cl-letf (((symbol-function 'tramp-get-remote-uid) #'sysml-test--remote-uid))
      (let* ((host (tramp-file-name-host (tramp-dissect-file-name root)))
             (named (format "/sysmlmock:someone@%s:" host))
             (other (format "/sysmlmock:another@%s:" host))
             (folder (directory-file-name root))
             (local (file-local-name folder)))
        (should (file-exists-p root))
        (should (equal (sysml-run-paths (concat root "m.sysml")
                                        (list folder (concat named "/lib")
                                              (concat other "/lib")))
                       (list folder (concat (file-remote-p root) "/lib"))))
        (should (equal (sysml-run-paths (concat named "/work/m.sysml")
                                        (list (concat named "/work") folder))
                       (list (concat named "/work") (concat named local))))
        (should (equal (sysml-run-paths (concat other "/work/m.sysml")
                                        (list (concat other "/work") folder))
                       (list (concat other "/work"))))))))

(ert-deftest sysml-mode-runs-an-element-on-the-host-of-its-model ()
  (sysml-test--with-remote-host root path
    (let* ((tool (expand-file-name "sysml" path))
           (model (expand-file-name "model.sysml" root))
           (ran (expand-file-name "ran" root))
           (exec-path nil)
           (compilation-buffer nil))
      ;; Stands for `sysml': records where it ran and what it was given, under
      ;; a name the test waits for only once the record is whole.
      (sysml-test--executable
       tool "#!/bin/sh\n{ pwd; printf '%s\\n' \"$@\"; } > ran.part && mv ran.part ran\n")
      (write-region "package Demo { action def Fly; }\n" nil model)
      (unwind-protect
          (progn
            (setq compilation-buffer
                  (sysml-run-element "action" "Demo::Fly" (list root)
                                     (let ((default-directory root))
                                       (sysml-find-tool nil root t))))
            ;; The stub writes `ran' behind TRAMP's back, whose cache would
            ;; keep an early poll's "no such file" for ten seconds.
            (let ((remote-file-name-inhibit-cache t))
              (sysml-test--wait (lambda () (file-exists-p ran)))
              (should (equal (with-temp-buffer
                               (insert-file-contents ran)
                               (split-string (buffer-string) "\n" t))
                             (list (directory-file-name (file-local-name root))
                                   "-action" "Demo::Fly" (file-local-name root))))))
        (when (buffer-live-p compilation-buffer)
          (when-let* ((process (get-buffer-process compilation-buffer)))
            (delete-process process))
          (kill-buffer compilation-buffer))))))

;;;; Files and imenu

(ert-deftest sysml-mode-file-associations ()
  (should (eq (assoc-default "m.sysml" auto-mode-alist #'string-match) 'sysml-mode))
  (should (eq (assoc-default "m.kerml" auto-mode-alist #'string-match) 'kerml-mode)))

(ert-deftest sysml-mode-imenu ()
  (with-temp-buffer
    (insert "package P {\n    abstract part def Vehicle;\n    action def 'Drive It';\n}\n")
    (sysml-mode)
    (let ((index (funcall imenu-create-index-function)))
      (should (assoc "P" (cdr (assoc "Packages" index))))
      (should (assoc "Vehicle" (cdr (assoc "Definitions" index))))
      (should (assoc "'Drive It'" (cdr (assoc "Definitions" index)))))))

(ert-deftest sysml-mode-fontifies-every-repository-model ()
  "Every example model fontifies without error."
  (dolist (file (directory-files-recursively
                 (expand-file-name "examples" sysml-test--repo) "\\.\\(sysml\\|kerml\\)\\'"))
    (with-temp-buffer
      (insert-file-contents file)
      (if (string-suffix-p ".kerml" file) (kerml-mode) (sysml-mode))
      (font-lock-ensure))))

(provide 'sysml-mode-test)

;;; sysml-mode-test.el ends here
