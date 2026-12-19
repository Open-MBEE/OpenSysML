;;; sysml-mode.el --- Major modes for SysML v2 and KerML  -*- lexical-binding: t; -*-

;; Copyright The OpenSysML Authors
;; SPDX-License-Identifier: Apache-2.0

;; Author: The OpenSysML Authors
;; URL: https://github.com/Open-MBEE/OpenSysML
;; Version: 0.1.0
;; Package-Requires: ((emacs "29.1"))
;; Keywords: languages

;;; Commentary:

;; Major modes for SysML v2 (`.sysml') and KerML (`.kerml') source.
;;
;; Highlighting is generated from OpenSysML's lexer (see
;; `sysml-mode-keywords.el'), so every reserved word is coloured and the
;; list cannot drift from the language.  Indentation follows the rule
;; `sysml-lsp' formats by: one level per open brace, and one more for a
;; line that continues the statement above it.
;;
;; `sysml-lsp.el' connects the modes to the OpenSysML language server
;; through lsp-mode, and `sysml-eglot.el' through Eglot.

;;; Code:

(require 'compile)
(require 'project)
(require 'xref)
(require 'seq)
(require 'sysml-mode-keywords)
(require 'url-parse)
(require 'url-util)

(declare-function tramp-tramp-file-p "tramp")
(declare-function tramp-dissect-file-name "tramp")
(declare-function tramp-get-method-parameter "tramp")
(declare-function tramp-file-name-user "tramp")
(declare-function tramp-file-name-port-or-default "tramp")
(declare-function tramp-get-connection-process "tramp")
(declare-function tramp-get-remote-uid "tramp")
(defvar tramp-unknown-id-string)
(declare-function tramp-file-name-domain "tramp")
(declare-function tramp-file-name-host "tramp")
(declare-function tramp-file-name-port "tramp")
(declare-function tramp-file-name-hop "tramp")

(defgroup sysml nil
  "SysML v2 and KerML editing."
  :group 'languages
  :prefix "sysml-"
  :link '(url-link "https://github.com/Open-MBEE/OpenSysML"))

(defcustom sysml-indent-offset 4
  "Columns per nesting level.
The default matches the language server's formatter."
  :type 'natnum
  :safe #'natnump)

;;;; Faces

(defgroup sysml-faces nil
  "Faces used to highlight SysML v2 and KerML."
  :group 'sysml
  :group 'faces)

(defface sysml-declaration-keyword-face
  '((t :inherit font-lock-keyword-face))
  "Face for keywords that declare an element, such as `part' and `def'.")

(defface sysml-control-keyword-face
  '((t :inherit font-lock-keyword-face))
  "Face for behavioural keywords, such as `then', `accept' and `transition'.")

(defface sysml-modifier-keyword-face
  '((t :inherit font-lock-type-face))
  "Face for modifiers, such as `abstract', `in' and `private'.")

(defface sysml-relationship-keyword-face
  '((t :inherit font-lock-builtin-face))
  "Face for relationship keywords, such as `specializes' and `import'.")

(defface sysml-operator-keyword-face
  '((t :inherit font-lock-operator-face))
  "Face for word operators, such as `and', `implies' and `istype'.")

(defface sysml-other-keyword-face
  '((t :inherit font-lock-keyword-face))
  "Face for reserved words outside the other keyword categories.")

(defface sysml-contextual-keyword-face
  '((t :inherit font-lock-preprocessor-face))
  "Face for words read as syntax in one position only, such as `chain'.
The lexer does not reserve them, so they are highlighted only where they
introduce syntax.")

(defface sysml-constant-face
  '((t :inherit font-lock-constant-face))
  "Face for `true', `false' and `null'.")

(defface sysml-declaration-name-face
  '((t :inherit font-lock-type-face))
  "Face for the name a definition, package, namespace or alias introduces.")

(defface sysml-type-reference-face
  '((t :inherit font-lock-type-face))
  "Face for the type a feature is typed by, specializes or redefines.")

(defface sysml-namespace-face
  '((t :inherit font-lock-constant-face))
  "Face for a namespace segment of a qualified name, as in `ScalarValues::'.")

(defface sysml-quoted-name-face
  '((t :inherit font-lock-variable-name-face))
  "Face for a quoted name, such as `'left wheel''.")

(defface sysml-number-face
  '((t :inherit font-lock-number-face))
  "Face for numeric literals.")

(defface sysml-operator-face
  '((t :inherit font-lock-operator-face))
  "Face for symbolic operators.")

(defface sysml-escape-face
  '((t :inherit font-lock-escape-face))
  "Face for a backslash escape inside a string or quoted name.")

(defconst sysml--category-faces
  '((constant . sysml-constant-face)
    (declaration . sysml-declaration-keyword-face)
    (control . sysml-control-keyword-face)
    (modifier . sysml-modifier-keyword-face)
    (relationship . sysml-relationship-keyword-face)
    (operator . sysml-operator-keyword-face)
    (other . sysml-other-keyword-face))
  "The face each keyword category of `sysml-mode-keyword-groups' gets.")

;;;; Syntax

(defconst sysml-base-mode-syntax-table
  (let ((table (make-syntax-table)))
    ;; `//' starts a note to end of line (style a), `/* */' a block comment
    ;; (style b, so the two do not close each other).
    (modify-syntax-entry ?/ ". 124" table)
    (modify-syntax-entry ?* ". 23b" table)
    (modify-syntax-entry ?\n ">" table)
    (modify-syntax-entry ?\r ">" table)
    (modify-syntax-entry ?\" "\"" table)
    ;; A quoted name is a string to the syntax table, so its contents are never
    ;; read as code; font-lock gives it its own face.
    (modify-syntax-entry ?' "\"" table)
    (modify-syntax-entry ?\\ "\\" table)
    (modify-syntax-entry ?_ "_" table)
    (dolist (c '(?: ?> ?< ?= ?+ ?- ?% ?^ ?~ ?! ?& ?| ?? ?@ ?# ?$ ?. ?, ?\;))
      (modify-syntax-entry c "." table))
    table)
  "Syntax table for `sysml-base-mode'.")

(defconst sysml--syntax-propertize
  (syntax-propertize-rules
   ;; `//* ... */' is a multi-line note, which reads as a block comment once
   ;; its first slash is plain punctuation.  The lexer looks for `//*' before
   ;; `//', so this must win over the line-comment reading.
   ("\\(/\\)/\\*" (1 (unless (nth 8 (save-excursion
                                       (save-restriction (widen) (syntax-ppss (match-beginning 0)))))
                       (string-to-syntax ".")))))
  "Function to apply syntax properties to the multi-line note opener.")

(defun sysml--syntactic-face (state)
  "Return the face for the string or comment described by STATE.
A quoted name is a string to the syntax table, but is a name."
  (cond
   ((eq (nth 3 state) ?') 'sysml-quoted-name-face)
   ((nth 3 state) 'font-lock-string-face)
   (t 'font-lock-comment-face)))

(defun sysml--match-note-opener (limit)
  "Find the next `//*' note opener before LIMIT, for font-lock.
Its first slash is punctuation to the syntax table, so the syntactic pass
leaves it unfaced; match it so it reads as part of the note."
  (let (found)
    (while (and (not found) (search-forward "//*" limit t))
      (let ((slash (- (point) 3)))
        (setq found (and (nth 4 (save-excursion (syntax-ppss (point))))
                         (not (nth 8 (save-excursion (syntax-ppss slash))))))
        (when found
          (set-match-data (list slash (1+ slash))))))
    found))

;;;; Font-lock

(defconst sysml--identifier "[A-Za-z_][A-Za-z0-9_]*"
  "Regexp matching an unquoted name.")

(defconst sysml--name
  (concat "\\(?:" sysml--identifier "\\|'\\(?:[^'\\\n]\\|\\\\.\\)*'\\)")
  "Regexp matching an unquoted or quoted name.")

(defun sysml--words (words)
  "Return a regexp matching any of WORDS as a whole symbol."
  (concat "\\_<" (regexp-opt words t) "\\_>"))

(defconst sysml--type-reference
  (concat "\\(::>\\|:>>\\|:>\\|:\\)[ \t]*"
          "\\(?:" sysml--identifier "::\\)*"
          "\\(" sysml--name "\\)")
  "Regexp matching a typing or specialization operator and the type after it.")

(defconst sysml--declaration-name
  (concat "\\_<" (regexp-opt sysml-mode-declaration-introducers)
          "\\_>[ \t]+\\(?:" sysml--name "::\\)*\\(" sysml--name "\\)")
  "Regexp matching a declaration introducer and the last segment of its name.")

(defun sysml--in-text-p (pos)
  "Return non-nil when POS is inside a comment, string or quoted name."
  (save-excursion (nth 8 (syntax-ppss pos))))

(defun sysml--matcher (regexp &optional accept)
  "Return a font-lock matcher for REGEXP that skips matches inside text.
A match starting in a comment or string is skipped, as is one ACCEPT,
called with the match data set, rejects."
  (lambda (limit)
    (let (found)
      (while (and (not found) (re-search-forward regexp limit t))
        (setq found (and (not (sysml--in-text-p (match-beginning 0)))
                         (or (null accept) (funcall accept))))
        (unless found
          (goto-char (1+ (match-beginning 0)))))
      found)))

(defconst sysml--match-declaration-name (sysml--matcher sysml--declaration-name)
  "Font-lock matcher for the name a declaration introduces.")

(defconst sysml--match-type-reference
  (sysml--matcher sysml--type-reference
                  ;; A bare `:' that is the second half of `::' types nothing.
                  (lambda () (not (and (string= (match-string 1) ":")
                                       (eq (char-before (match-beginning 1)) ?:)))))
  "Font-lock matcher for a typing or specialization and its type.")

(defun sysml--font-lock-keywords (language)
  "Return the font-lock keywords for LANGUAGE, `sysml' or `kerml'."
  (append
   '((sysml--match-note-opener (0 'font-lock-comment-delimiter-face)))
   ;; The name a declaration introduces, e.g. `part def Vehicle', and the type
   ;; after `:', `:>', `:>>' or `::>', e.g. `part engine : Engine'.  Both
   ;; override a quoted name's face: `'Left Wheel'' is a name, and this says
   ;; which kind.  Leading namespace segments get the namespace face below.
   `((,sysml--match-declaration-name (1 'sysml-declaration-name-face t))
     (,sysml--match-type-reference
      (1 'sysml-operator-face)
      (2 'sysml-type-reference-face t)))
   (mapcar (lambda (group)
             (let ((face (alist-get (car group) sysml--category-faces)))
               (unless face
                 (error "No face for keyword category %s" (car group)))
               `(,(sysml--words (cdr group)) (1 ',face))))
           sysml-mode-keyword-groups)
   `((,(sysml--words (alist-get language sysml-mode-contextual-words))
      (1 'sysml-contextual-keyword-face))
     ;; A namespace segment of a qualified name, e.g. `ScalarValues::Real'.
     (,(concat "\\_<\\(" sysml--identifier "\\)::")
      (1 'sysml-namespace-face))
     ;; Numbers, including the lexer's leading-dot reals such as `.5', which
     ;; go first: a match that is partly faced already is skipped whole.
     ("\\(?:^\\|[^.0-9A-Za-z_]\\)\\(\\.[0-9]+\\(?:[eE][+-]?[0-9]+\\)?\\)\\_>"
      (1 'sysml-number-face))
     ("\\_<[0-9]+\\(?:\\.[0-9]+\\)?\\(?:[eE][+-]?[0-9]+\\)?\\_>"
      (0 'sysml-number-face))
     (":>>\\|::>\\|:>\\|:=\\|=>\\|->\\|\\.\\.\\|\\*\\*\\|[=+*<>!&|^~?@%-]\\|/\\(?:[^/*]\\|$\\)"
      (0 'sysml-operator-face))
     ;; Escapes inside strings and quoted names.
     ("\\\\."
      (0 (when (nth 3 (syntax-ppss)) 'sysml-escape-face) prepend)))))

;;;; Indentation

;; The rule is the formatter's (internal/syntax/format/format.go), read off the
;; tokens of the statement a line is in rather than the lines above it.

(defconst sysml--punctuation
  (sort (list "===" "!==" "::>" ":>>" "??" "==" "!=" "@@" "<=" ">=" ".." "**" "->"
              ".?" "::" ":=" ":>" "=>" "?" "|" "&" "@" "<" ">" "+" "-" "*" "/" "%"
              "^" "~" "." "#" "(" ")" "[" "]" "," "$" "=" "{" "}" ";" ":")
        (lambda (a b) (> (length a) (length b))))
  "The lexer's punctuation tokens, longest first.")

(defconst sysml--infix
  '("|" "&" "==" "!=" "===" "!==" "<" ">" "<=" ">=" ".." "+" "-" "*" "/" "%"
    "**" "^" "." "->" ".?" "," "::" "=" ":" ":=" ":>" ":>>" "::>" "=>")
  "Tokens joining two operands or clauses.
A line break on either side of one falls inside a phrase.  Mirrors
`infix' in the formatter.")

(defconst sysml--incomplete-before
  (append sysml--infix '("(" "[" "?" "??" "~" "@" "@@" "#" "$"))
  "Tokens that cannot end a phrase.  Mirrors `incompleteBefore' in the formatter.")

(defconst sysml--clause-keywords
  '("from" "to" "of" "via" "about" "typed" "defined" "by" "subsets" "redefines"
    "references" "crosses" "specializes" "conjugates" "chains" "and" "or" "xor"
    "implies" "istype" "hastype" "as" "meta")
  "Keywords joining two clauses or operands, as an infix token does.
Mirrors `clauseKeywords' in the formatter.")

(defconst sysml--annotation-keywords '("doc" "comment" "rep" "language")
  "Keywords opening an element that its `/* */' body ends.
Mirrors `annotationKeywords' in the formatter.")

(defconst sysml--statement-end '(";" "{" "}")
  "Tokens after which the next one starts a statement.")

(defconst sysml--punctuation-regexp
  (mapconcat #'regexp-quote sysml--punctuation "\\|")
  "Regexp matching the longest punctuation token at point.")

(defun sysml--read-token ()
  "Move over the token at point and return it as (KIND . TEXT).
KIND is `note', `comment', `punctuation', `word' or `other'; a string, a
quoted name and a number are `other', so their text is never read as code."
  (let ((start (point))
        (kind 'other))
    (cond
     ((looking-at-p "//\\|/\\*")
      (setq kind (if (looking-at-p "//") 'note 'comment))
      ;; The first slash of `//*' is punctuation before a block comment.
      (when (looking-at-p "//\\*") (forward-char))
      ;; A comment left open runs to the end of the buffer.
      (unless (forward-comment 1) (goto-char (point-max))))
     ((eq (char-syntax (char-after)) ?\")
      (condition-case nil (forward-sexp) (scan-error (goto-char (point-max)))))
     ;; `.5' is a number, not `.' followed by one.
     ((looking-at "[0-9]*\\.[0-9]+\\|[0-9]+")
      (goto-char (match-end 0))
      (skip-syntax-forward "w_"))
     ((memq (char-syntax (char-after)) '(?w ?_))
      (setq kind 'word)
      (skip-syntax-forward "w_"))
     ((looking-at sysml--punctuation-regexp)
      (setq kind 'punctuation)
      (goto-char (match-end 0)))
     (t (forward-char)))
    (cons kind (buffer-substring-no-properties start (point)))))

(defun sysml--statement-start ()
  "Move to the end of the token closing the statement before point.
Return that token, or nil at the beginning of the buffer when there is none."
  (while (and (re-search-backward "[;{}]" nil 'move)
              (nth 8 (syntax-ppss))))
  (when (looking-at "[;{}]")
    (goto-char (match-end 0))
    (match-string-no-properties 0)))

(defvar-local sysml--scan-cache nil
  "The scan state at the line indented last, as (MARKER START . STATE).
STATE is the list `sysml--continuation-level' keeps while reading the statement
beginning at START, as it stood before the first token of the line at MARKER,
so that indenting the lines of one statement in turn reads each token once.")

(defun sysml--invalidate-scan-cache (beg _end)
  "Forget the cached scan state on an edit at BEG, when that is before it."
  (when (and sysml--scan-cache (< beg (car sysml--scan-cache)))
    (set-marker (car sysml--scan-cache) nil)
    (setq sysml--scan-cache nil)))

(defun sysml--continuation-level ()
  "Return how many levels deeper than its statement to indent the line at point.
Point is at the line's first non-blank character, or at the end of a blank
line, which is indented as the text about to be typed there.  Mirrors
`continues', `continuationLevel' and `trackAnnotation' in the formatter: one
level for a line carrying on the statement above it, two for one inside a
clause whose keyword began a line above."
  (let ((target (point))
        (line (line-beginning-position))
        ;; The last code token: punctuation as its text, anything else as t.
        level level-known start
        last-code clause annotating body-ended in-clause-line)
    (save-excursion
      (syntax-propertize (line-end-position))
      (setq last-code (sysml--statement-start)
            start (point))
      ;; A cached line of this statement stands in for the tokens before it.
      (pcase sysml--scan-cache
        ((and `(,marker ,cached-start . ,state)
              (guard (and (= cached-start start) (<= marker line))))
         (goto-char marker)
         (pcase-setq `(,last-code ,clause ,annotating ,body-ended ,in-clause-line)
                     state)))
      (while (progn (skip-chars-forward " \t\n\r\f" target)
                    (not level-known))
        (when (setq level-known (>= (point) target))
          (setq sysml--scan-cache
                (list (set-marker (or (car sysml--scan-cache) (make-marker)) line)
                      start last-code clause annotating body-ended in-clause-line)))
        (let* ((line-start (save-excursion (skip-chars-backward " \t") (bolp)))
               (ended (or body-ended (member last-code sysml--statement-end)))
               (token (unless (eolp) (sysml--read-token)))
               (kind (car token))
               (text (cdr token))
               (punctuation (and (eq kind 'punctuation) text))
               (clause-keyword (and (eq kind 'word) (member text sysml--clause-keywords))))
          (when line-start
            (setq level
                  (cond
                   ((or (member punctuation '("{" "}" ")" "]"))
                        ended
                        (not (or (member last-code sysml--incomplete-before)
                                 (member punctuation sysml--infix)
                                 clause clause-keyword)))
                    (setq in-clause-line nil)
                    0)
                   (clause-keyword (setq in-clause-line t) 1)
                   (in-clause-line 2)
                   (t 1))))
          (pcase kind
            ('note nil)
            ('comment (setq body-ended (or annotating ended (not last-code))
                            annotating nil))
            (_ (setq last-code (or punctuation t)
                     clause clause-keyword
                     body-ended nil)
               (if (member punctuation sysml--statement-end)
                   (setq in-clause-line nil annotating nil)
                 (setq annotating (or annotating
                                      (and (eq kind 'word)
                                           (member text sysml--annotation-keywords))))))))))
    (or level 0)))

(defun sysml--brace-depth (ppss)
  "Return how many of the brackets open in PPSS are braces."
  (seq-count (lambda (pos) (eq (char-after pos) ?{)) (nth 9 ppss)))

(defun sysml--indentation ()
  "Return the column for the current line, or nil to leave it as written."
  (save-excursion
    (back-to-indentation)
    (let ((ppss (syntax-ppss)))
      ;; A multi-line comment or note is the author's text, kept verbatim.
      (unless (nth 8 ppss)
        (let ((depth (sysml--brace-depth ppss)))
          (when (looking-at-p "}")
            (setq depth (max 0 (1- depth))))
          (* (+ depth (sysml--continuation-level)) sysml-indent-offset))))))

(defun sysml-indent-line ()
  "Indent the current line as the language server's formatter would."
  (interactive)
  (let ((column (sysml--indentation)))
    (when column
      (if (<= (current-column) (current-indentation))
          (indent-line-to column)
        (save-excursion (indent-line-to column))))))

;;;; Filling

(defconst sysml--comment-paragraph-separate "[ \t]*\\*?[ \t]*$"
  "Regexp matching a blank line, or one holding only the `*' prefix, of a comment.")

(defconst sysml--list-mark "\\(?:[-+]\\|[0-9]+[.)]\\)[ \t]"
  "Regexp matching the mark of a list item in a comment and the blank after it.")

(defconst sysml--comment-paragraph-start
  (concat "[ \t]*\\*?[ \t]*\\(?:$\\|" sysml--list-mark "\\)")
  "Regexp matching a comment line that begins a paragraph: a blank or list item.")

(defun sysml--comment-at-point ()
  "Return the syntax state inside the comment at point or on its line, or nil.
That is the comment the line starts in, else the first one opening on it."
  (let ((ppss (syntax-ppss)))
    (cond
     ((nth 4 ppss) ppss)
     ((nth 4 (setq ppss (save-excursion (syntax-ppss (line-beginning-position))))) ppss)
     (t (save-excursion
          (forward-line 0)
          (when (comment-search-forward (line-end-position) t)
            (syntax-ppss)))))))

(defun sysml--comment-line-prefix (&optional marker)
  "Return the prefix of the comment line at point, with a list mark blanked.
MARKER is a regexp matching the comment's decoration, a leading `*' when
nil.  A space always follows the decoration: a wrapped word starting with
`/' must not close a comment, nor one starting with `*' open a `//*' note."
  (looking-at (concat "\\([ \t]*\\)\\(" (or marker "\\*?") "\\)\\([ \t]*\\)\\("
                      sysml--list-mark "[ \t]*\\)?"))
  (concat (match-string 1) (match-string 2)
          (if (and (not (string-empty-p (match-string 2))) (string-empty-p (match-string 3)))
              " "
            (match-string 3))
          (make-string (length (match-string 4)) ?\s)))

(defun sysml--comment-fill-prefix (from to opener)
  "Return the prefix of the comment lines from FROM to TO after their first.
The second line gives it; a lone first line gives it from OPENER, the `/*'
it holds, and the list item after it, or from its own prefix."
  (save-excursion
    (goto-char from)
    (cond
     ((< (line-beginning-position 2) to)
      (forward-line)
      (sysml--comment-line-prefix))
     ((<= from opener)
      (goto-char (1+ opener))
      (concat (make-string (current-column) ?\s) (sysml--comment-line-prefix)))
     (t (sysml--comment-line-prefix)))))

(defun sysml--unpad-comment-line (marker justify)
  "Take out the padding before the text of the comment line at point.
MARKER is a regexp matching the decoration of the line.  Text set flush
right or centred is padded after a list mark, or after the decoration where
there is none, and the prefix of the wrapped lines is read from there, so
when JUSTIFY, as for `fill-paragraph', sets the text so those blanks are
made one.  The indentation of a list mark is that of its item and is kept."
  (when (memq (if (memq justify '(nil t)) (current-justification) justify)
              '(right center))
    (save-excursion
      (when (looking-at marker)
        (goto-char (match-end 0))
        (when (looking-at (concat "[ \t]*" sysml--list-mark))
          (goto-char (1- (match-end 0))))
        (when (looking-at "\\([ \t]+\\)[^ \t\n]")
          (replace-match " " t t nil 1))))))

(defun sysml--fill-comment-text (from to text justify &optional squeeze-after)
  "Fill the comment paragraph from FROM to TO, justifying only its text.
TEXT is where the text begins after the opener of the comment, on the first
line.  That line is justified from TEXT on, so that what precedes the
comment is left as it is; the lines below it are justified after
`fill-prefix'.  JUSTIFY is as for `fill-region-as-paragraph', as is
SQUEEZE-AFTER."
  ;; `current-justification' is nil for a default of `none', where nothing
  ;; is filled; a JUSTIFY of `none' fills and leaves the lines ragged.
  ;; The justification of the text is read where it begins: point may be at
  ;; the newline after it, which a `justification' property need not cover.
  (let ((how (if (memq justify '(nil t))
                 ;; A JUSTIFY of t fills also where the text is set to none.
                 (or (save-excursion (goto-char text) (current-justification))
                     (and justify 'none))
               justify))
        (end (copy-marker to))
        ;; The fill squeezes the spaces before the text, which begins after
        ;; a list mark.
        (text (save-excursion
                (goto-char text)
                (when (looking-at (concat sysml--list-mark "[ \t]*"))
                  (goto-char (match-end 0)))
                (point-marker))))
    (when how
      ;; Asked for by name, so that neither `default-justification' nor a
      ;; `justification' property of `none' on the text stops the fill.
      (fill-region-as-paragraph from end 'left nil squeeze-after)
      (unless (memq how '(left none))
        (save-excursion
          (goto-char text)
          ;; `justify-current-line' looks for `fill-prefix' after the
          ;; indentation of the line.
          (let ((prefix (string-trim-left (or fill-prefix "")))
                (fill-prefix (buffer-substring (progn (back-to-indentation) (point)) text)))
            (while (progn
                     ;; The last line of the paragraph is the last with text.
                     (justify-current-line how
                                           (save-excursion
                                             (end-of-line)
                                             (skip-chars-forward " \t\n" end)
                                             (>= (point) end))
                                           t)
                     (setq fill-prefix prefix)
                     (and (zerop (forward-line)) (< (point) end))))))))
    (set-marker text nil)
    (set-marker end nil)))

(defun sysml--fill-block-comment (opener justify)
  "Fill the paragraph at point of the `/* */' comment starting at OPENER.
JUSTIFY is as for `fill-paragraph'.  Code before the `/*' and a line holding
only the `/*' or `*/' are left as they are, also when the text is justified;
text keeps its `/*' and `*/'."
  (let* ((closer (save-excursion
                   (goto-char opener)
                   (if (forward-comment 1) (point) (point-max))))
         (start (save-excursion
                  (goto-char opener)
                  (if (looking-at-p "/\\*+[ \t]*$")
                      (line-beginning-position 2)
                    (line-beginning-position))))
         (end (save-excursion
                (goto-char closer)
                (if (looking-back "^[ \t]*\\*+/" (line-beginning-position))
                    (line-beginning-position)
                  closer)))
         (paragraph-separate sysml--comment-paragraph-separate)
         (paragraph-start sysml--comment-paragraph-start)
         (fill-nobreak-predicate
          (append (list (lambda () (looking-at-p "[ \t]*\\*+/"))
                        (lambda () (looking-back "/\\*+[ \t]*" (line-beginning-position))))
                  fill-nobreak-predicate)))
    (save-excursion
      (save-restriction
        (narrow-to-region start end)
        (forward-line (if (and (eobp) (bolp)) -1 0))
        (when (zerop (forward-paragraph))
          (let* ((to (point-marker))
                 (from (max opener (progn (backward-paragraph) (point))))
                 (text
                  (progn
                    (if (/= from opener)
                        ;; `backward-paragraph' stops on the line that
                        ;; separates the paragraph from the one above it.
                        (while (and (looking-at-p paragraph-separate)
                                    (zerop (forward-line))
                                    (< (point) to)))
                      (goto-char opener)
                      (sysml--unpad-comment-line "/\\*+" justify)
                      (forward-line))
                    (when (< (point) to)
                      (back-to-indentation)
                      (sysml--unpad-comment-line "\\*?" justify))
                    (if (= from opener)
                        (progn (goto-char opener) (skip-chars-forward "/*"))
                      (skip-chars-forward "*"))
                    (skip-chars-forward " \t")
                    (point)))
                 (fill-prefix (sysml--comment-fill-prefix from to opener)))
            (sysml--fill-comment-text from to text justify)))))))

(defun sysml--line-note-line-p ()
  "Return non-nil if the line at point has nothing but a `//' note."
  (save-excursion
    (back-to-indentation)
    (and (looking-at-p "//")
         (let* ((opener (point))
                (ppss (syntax-ppss (+ opener 2))))
           (and (nth 4 ppss) (not (nth 7 ppss)) (eql (nth 8 ppss) opener))))))

(defconst sysml--line-note-item (concat "[ \t]*//+[ \t]*" sysml--list-mark)
  "Regexp matching a `//' note line up to the mark of its list item.")

(defun sysml--line-note-text-regexp (opener)
  "Return a regexp matching a line of text after the marker of OPENER.
The marker is the `//' or `///' of the note there, first on the line."
  (save-excursion
    (goto-char opener)
    (concat "[ \t]*"
            (regexp-quote (buffer-substring opener (+ opener (skip-chars-forward "/"))))
            "\\(?:[^/ \t\n]\\|[ \t]+[^ \t\n]\\)")))

(defun sysml--trailing-note-opener ()
  "Return the `//' of the note after code or a comment on the line at point.
Return nil if the line ends in no such note."
  (save-excursion
    (end-of-line)
    (let ((ppss (syntax-ppss)))
      (and (nth 4 ppss) (not (nth 7 ppss))
           (> (nth 8 ppss) (progn (back-to-indentation) (point)))
           (nth 8 ppss)))))

(defun sysml--line-note-paragraph-opener (opener)
  "Return the `//' that begins the paragraph of the note at OPENER.
The paragraph runs up over the notes alone on their lines with text after
the same `//' or `///', stops at a list item, and takes in the note with
such text after code or a comment on the line above them."
  (save-excursion
    (goto-char opener)
    (let ((note (sysml--line-note-text-regexp opener))
          above)
      (forward-line 0)
      (while (and (sysml--line-note-line-p) (looking-at-p note)
                  (not (looking-at-p sysml--line-note-item))
                  (zerop (forward-line -1))
                  (setq above (if (sysml--line-note-line-p)
                                  (and (looking-at-p note)
                                       (progn (back-to-indentation) (point)))
                                (sysml--trailing-note-opener)))
                  (progn (goto-char above) (looking-at-p note)))
        (setq opener above)
        (forward-line 0))
      opener)))

(defun sysml--line-note-item-mark-p ()
  "Return non-nil if point is in or just after the list mark of a `//' note.
A line broken there would leave the mark with no text of its item."
  (let ((opener (nth 8 (syntax-ppss)))
        (pos (point)))
    (and opener
         (save-excursion
           (goto-char opener)
           (and (looking-at (concat "//+[ \t]*" sysml--list-mark "[ \t]*"))
                (<= pos (match-end 0)))))))

(defun sysml--fill-line-notes (opener justify)
  "Fill the paragraph of the `//' note at OPENER.
The paragraph begins as `sysml--line-note-paragraph-opener' has it and takes
in the notes alone on the lines below with text after the same `//' or
`///', up to a list item; a `//*' note is not one of them.  It is filled
from its first `//' on, so that code or a comment before that is left as it
is, and the wrapped lines take the column of that `//' with a space after
the marker and the list mark blanked: `fill-comment-paragraph' reads the
first comment of a line and justifies the whole of it.  A note with no text
separates paragraphs: it is left as it is and the paragraph of the notes
below it is filled.  A line is not broken after a list mark.  JUSTIFY is as
for `fill-paragraph'."
  (save-excursion
    (goto-char opener)
    (skip-chars-forward "/")
    (if (looking-at-p "[ \t]*$")
        ;; `forward-line' counts the blanks that end the buffer as a line.
        (when (and (zerop (forward-line)) (bolp) (sysml--line-note-line-p))
          (back-to-indentation)
          (sysml--fill-line-notes (point) justify))
      (setq opener (sysml--line-note-paragraph-opener opener))
      (goto-char opener)
      (sysml--unpad-comment-line "//+" justify)
      (let* ((note (sysml--line-note-text-regexp opener))
             (fill-prefix (concat (make-string (current-column) ?\s)
                                  (sysml--comment-line-prefix "//+")))
             (text (progn (skip-chars-forward "/") (skip-chars-forward " \t") (point)))
             (to (progn
                   (while (and (zerop (forward-line)) (sysml--line-note-line-p)
                               (looking-at-p note) (not (looking-at-p sysml--line-note-item))))
                   (skip-chars-backward "\n" text)
                   (point)))
             (fill-nobreak-predicate
              (append (list (lambda () (<= (point) text)) #'sysml--line-note-item-mark-p)
                      fill-nobreak-predicate)))
        (sysml--fill-comment-text opener to text justify text)))))

(defun sysml--note-opener-p (opener)
  "Return non-nil if the `/*' at OPENER opens a `//*' note.
The first slash of a `//*' is punctuation, not part of the comment."
  (equal (syntax-after (1- opener)) (string-to-syntax ".")))

(defun sysml--skip-notes-backward ()
  "Move point back over whitespace and notes, which the parser skips.
A `/* */' comment is a token to the parser, so point stops after it."
  (let ((end (point)))
    (while (and (forward-comment -1)
                (cond ((looking-at-p "//"))
                      ((sysml--note-opener-p (point)) (backward-char) t)))
      (setq end (point)))
    (goto-char end)
    (skip-chars-backward " \t\n")))

(defun sysml--representation-body-p (opener)
  "Return non-nil if the `/*' at OPENER opens the body of a representation.
That `/*' follows `language' and its string, with only notes between them,
and opens text in that language."
  (save-excursion
    (goto-char opener)
    (sysml--skip-notes-backward)
    (when-let* (((eq (char-before) ?\"))
                (string-start (nth 8 (syntax-ppss (1- (point))))))
      (goto-char string-start)
      (sysml--skip-notes-backward)
      (looking-back "\\_<language" (line-beginning-position)))))

(defun sysml--fill-comment-paragraph (justify)
  "Fill the paragraph of the comment at point or on its line, if there is one.
JUSTIFY is as for `fill-paragraph'.  The body of a representation is left
alone."
  (let* ((ppss (sysml--comment-at-point))
         (opener (nth 8 ppss)))
    (cond
     ((null ppss))
     ((not (nth 7 ppss)) (sysml--fill-line-notes opener justify))
     ((and (not (sysml--note-opener-p opener)) (sysml--representation-body-p opener)))
     (t (sysml--fill-block-comment opener justify)))))

(defvar fill-region-as-paragraph-function)

(defun sysml--fill-comments (from to justify)
  "Fill the comment paragraph at FROM or on its line, then each one up to TO.
Code is left alone.  JUSTIFY is as for `fill-paragraph'.  Leave point past
TO and the last paragraph filled, and return that paragraph's `fill-prefix'."
  (let* ((to (copy-marker (max from to)))
         (filled-to (copy-marker (point-min) t))
         prefix
         (fill-region-as-paragraph-function
          (lambda (beg end &rest args)
            (set-marker filled-to end)
            (setq prefix (apply (default-value 'fill-region-as-paragraph-function)
                                beg end args)))))
    (goto-char (min from to))
    (sysml--fill-comment-paragraph justify)
    (goto-char (max (point) filled-to))
    (while (< (point) to)
      (let ((start (point))
            (ppss (syntax-ppss)))
        (cond
         ((nth 4 ppss)
          (sysml--fill-comment-paragraph justify)
          (if (> filled-to start)
              (goto-char filled-to)
            (goto-char (nth 8 ppss))
            (unless (forward-comment 1) (goto-char (point-max)))))
         ((not (comment-search-forward to t)) (goto-char to)))))
    prefix))

(defun sysml-fill-paragraph (&optional justify)
  "Fill the paragraph of the comment at point or on its line; leave code alone.
JUSTIFY is as for `fill-paragraph'.  The body of a `rep' is code, so it is
left alone too.  This is `fill-paragraph-function' in `sysml-mode' and
`kerml-mode'; it returns t so code is never filled as text."
  (save-excursion (sysml--fill-comments (point) (point) justify))
  t)

(defun sysml-fill-region-as-paragraph (from to &optional justify _nosqueeze
                                            _squeeze-after)
  "Fill each comment paragraph from FROM to TO; leave code alone.
JUSTIFY is as for `fill-region-as-paragraph'; whitespace is made canonical
in the comment paragraphs filled.  This is `fill-region-as-paragraph-function'
in `sysml-mode' and `kerml-mode', so `fill-region' and `fill-paragraph' with
an active region fill comments alone (Emacs 31.1 and later)."
  (sysml--fill-comments from to justify))

;;;; imenu

(defconst sysml--imenu-generic-expression
  `(("Packages"
     ,(concat "^[ \t]*\\(?:[a-z]+[ \t]+\\)*\\(?:package\\|namespace\\)[ \t]+\\("
              sysml--name "\\)")
     1)
    ("Definitions"
     ,(concat "^[ \t]*\\(?:[a-z]+[ \t]+\\)*\\([a-z]+[ \t]+def\\)[ \t]+\\("
              sysml--name "\\)")
     2))
  "Index of packages and definitions, for imenu without a language server.")

;;;; Modes

(define-derived-mode sysml-base-mode prog-mode "SysML-base"
  "Parent mode of `sysml-mode' and `kerml-mode'."
  :abbrev-table nil
  :syntax-table sysml-base-mode-syntax-table
  (setq-local syntax-propertize-function sysml--syntax-propertize)
  (setq-local comment-start "// ")
  (setq-local comment-end "")
  (setq-local comment-start-skip "\\(?://+\\*?\\|/\\*+\\)[ \t]*")
  (setq-local comment-end-skip "[ \t]*\\*+/")
  (setq-local comment-multi-line t)
  (setq-local fill-paragraph-function #'sysml-fill-paragraph)
  (setq-local fill-region-as-paragraph-function #'sysml-fill-region-as-paragraph)
  (setq-local indent-line-function #'sysml-indent-line)
  (add-hook 'before-change-functions #'sysml--invalidate-scan-cache nil t)
  (setq-local indent-tabs-mode nil)
  (setq-local electric-indent-chars (append '(?{ ?} ?\;) electric-indent-chars))
  (setq-local imenu-generic-expression sysml--imenu-generic-expression)
  (setq-local font-lock-syntactic-face-function #'sysml--syntactic-face))

;;;###autoload
(define-derived-mode sysml-mode sysml-base-mode "SysML"
  "Major mode for editing SysML v2 models.

\\{sysml-mode-map}"
  (setq-local font-lock-defaults (list (sysml--font-lock-keywords 'sysml))))

;;;###autoload
(define-derived-mode kerml-mode sysml-base-mode "KerML"
  "Major mode for editing KerML models.

\\{kerml-mode-map}"
  (setq-local font-lock-defaults (list (sysml--font-lock-keywords 'kerml))))

;;;###autoload
(add-to-list 'auto-mode-alist '("\\.sysml\\'" . sysml-mode))
;;;###autoload
(add-to-list 'auto-mode-alist '("\\.kerml\\'" . kerml-mode))

;;;; The language server

(defconst sysml--server-executable "sysml-lsp"
  "Name of the language server; see `sysml--executable-name'.")

(defconst sysml--executable-suffix (if (eq system-type 'windows-nt) ".exe" "")
  "What the file name of an executable ends in on this machine.")

(defun sysml--executable-name (name where)
  "Return the file name of the executable NAME on the host of the file WHERE.
On this machine it ends in `sysml--executable-suffix'.  A host reached
over TRAMP is one with a POSIX shell, where it has no such ending."
  (if (file-remote-p where) name (concat name sysml--executable-suffix)))

(defcustom sysml-lsp-server-path nil
  "Absolute path to the `sysml-lsp' executable.
When nil, `bin/sysml-lsp' in the project root is used if it exists and
`sysml-project-builds' allows it, then `sysml-lsp' on the variable
`exec-path'.  lsp-mode and Eglot both start the server this names."
  :type '(choice (const :tag "Find it" nil) file)
  :risky t)

(defcustom sysml-lsp-server-args nil
  "Extra arguments passed to the language server, under lsp-mode and Eglot."
  :type '(repeat string)
  :risky t)

(defcustom sysml-project-builds nil
  "Whether the `sysml-lsp' and `sysml' a project builds in its `bin/' may be run.
An alist of project roots, a remote one under its full remote name, and
whether the executables there may be run; a root matches with or without
its trailing slash.  What is listed here stands before any answer given
to the question.  A project not listed is asked about once, when it holds
one of them, and the answer saved in `sysml-project-builds-file'; a
session that cannot ask, such as a batch one, runs neither."
  :type '(alist :key-type directory
                :value-type (choice (const :tag "Run them" t)
                                    (const :tag "Do not run them" nil)))
  :risky t)

(defcustom sysml-project-builds-file
  (locate-user-emacs-file "sysml-project-builds.eld")
  "File the answers about running project builds are saved in.
It holds an alist like `sysml-project-builds', read each time a build
is looked for, so an answer given or changed in another Emacs holds
here too.  Saving an answer changes the entry of its project alone,
holding the lock file of the same name with `.lock' added meanwhile."
  :type 'file
  :risky t)

(defvar sysml--project-build-answers nil
  "Answers of this session that could not be saved, like `sysml-project-builds'.")

(defun sysml--project-root ()
  "Return the root of the current buffer's project, or nil."
  (when-let* ((project (project-current)))
    (project-root project)))

(defun sysml--project-build-key (root)
  "Return the name `sysml-project-builds' lists the project root ROOT under.
A remote name is left unexpanded, which would need its host."
  (file-name-as-directory (if (file-remote-p root) root (expand-file-name root))))

(defun sysml--saved-project-builds ()
  "Return the answers saved in `sysml-project-builds-file'.
Signal an error when the file is there and is not such an alist."
  (when (file-exists-p sysml-project-builds-file)
    (let ((answers (with-temp-buffer
                     (insert-file-contents sysml-project-builds-file)
                     (read (current-buffer)))))
      (unless (and (listp answers)
                   (seq-every-p (lambda (entry)
                                  (and (consp entry) (stringp (car entry))
                                       (booleanp (cdr entry))))
                                answers))
        (error "Not a list of project builds: %s" sysml-project-builds-file))
      answers)))

(defvar sysml--project-builds-lock-wait 3
  "Seconds a save waits on one holder of the lock of `sysml-project-builds-file'.
A lock held that long was left by an Emacs that died, and is taken over.")

(defun sysml--project-builds-lock-holder (lock)
  "Return what the lock file LOCK names as its holder, or nil when it is gone."
  (condition-case nil
      (with-temp-buffer
        (insert-file-contents lock)
        (buffer-string))
    (file-error nil)))

(defun sysml--take-over-project-builds-lock (lock holder)
  "Remove the lock file LOCK when it still names HOLDER, which died.
It is moved aside before it is read again, and put back when another
saver took it meanwhile, so two savers taking over at once free it once."
  (let ((aside (make-temp-name (concat lock "."))))
    (when (condition-case nil
              (progn (rename-file lock aside) t)
            (file-error nil))
      (unless (equal (sysml--project-builds-lock-holder aside) holder)
        (condition-case nil
            (rename-file aside lock)
          (file-already-exists nil)))
      (ignore-errors (delete-file aside)))))

(defun sysml--take-project-builds-lock (lock)
  "Create the lock file LOCK and return the name written in it for this holder.
Signal an error when other savers still hold it after three waits."
  (let* ((me (format "%s %d %s %d" (system-name) (emacs-pid) (float-time) (random)))
         (wait sysml--project-builds-lock-wait)
         (give-up (+ (float-time) (* 3 wait)))
         holder since taken)
    (while (not taken)
      (condition-case nil
          ;; Emacs's own lock of the file written would fail two savers at once.
          (let ((create-lockfiles nil))
            (write-region me nil lock nil 'silent nil 'excl)
            (setq taken t))
        (file-already-exists
         (let ((now (float-time))
               (seen (sysml--project-builds-lock-holder lock)))
           (cond
            ((>= now give-up)
             (error "Other sessions hold the lock: %s" lock))
            ((not (equal seen holder)) (setq holder seen since now))
            ;; The same holder for the whole wait: no live save takes that long.
            ((and seen (>= (- now since) wait))
             (sysml--take-over-project-builds-lock lock seen)
             (setq holder nil)))
           (sleep-for 0.02)))))
    me))

(defun sysml--save-project-build (root allowed)
  "Save in `sysml-project-builds-file' whether the build of ROOT is ALLOWED.
A lock file beside it is held while the file is read anew and written
whole under another name first, so the answers another Emacs saves stay,
even at the same moment, and no reader sees half of it."
  (let* ((file (expand-file-name sysml-project-builds-file))
         (lock (concat file ".lock"))
         (_ (make-directory (file-name-directory file) t))
         (me (sysml--take-project-builds-lock lock))
         new)
    (unwind-protect
        (let ((others (seq-remove (lambda (entry)
                                    (string= (sysml--project-build-key (car entry)) root))
                                  (sysml--saved-project-builds))))
          (setq new (make-temp-file file))
          (with-temp-file new
            (insert ";; Whether the sysml-lsp and sysml each project builds may be run.\n")
            (let ((print-length nil)
                  (print-level nil))
              (pp (cons (cons root allowed) others) (current-buffer))))
          ;; A saver that judged this one dead holds the lock now, and its entry must stay.
          (unless (equal (sysml--project-builds-lock-holder lock) me)
            (error "Another session took over the lock: %s" lock))
          (rename-file new file t)
          (setq new nil))
      (when new
        (ignore-errors (delete-file new)))
      (when (equal (sysml--project-builds-lock-holder lock) me)
        (ignore-errors (delete-file lock))))))

(defun sysml--project-build-answer (root)
  "Return the entry for the project root ROOT, or nil when there is none.
`sysml-project-builds' stands before an answer this session could not
save, and that before those `sysml-project-builds-file' holds."
  (let* ((key (sysml--project-build-key root))
         (find (lambda (answers)
                 (seq-find (lambda (entry)
                             (string= (sysml--project-build-key (car entry)) key))
                           answers))))
    (or (funcall find sysml-project-builds)
        (funcall find sysml--project-build-answers)
        (funcall find (condition-case err
                          (sysml--saved-project-builds)
                        (error (message "Could not read the saved project builds: %s"
                                        (error-message-string err))
                               nil))))))

(defun sysml--project-build-allowed-p (root)
  "Return non-nil when the executables in the `bin/' of project ROOT may be run.
The user is asked the first time, and `sysml-project-builds-file'
records the answer, since opening a file of a checkout would otherwise
run what that checkout supplies."
  (let ((root (sysml--project-build-key root))
        (known (sysml--project-build-answer root)))
    (cond
     (known (cdr known))
     (noninteractive nil)
     (t (let ((allowed (y-or-n-p (format "Run the sysml-lsp and sysml built in %sbin/? "
                                         root))))
          (condition-case err
              (sysml--save-project-build root allowed)
            (error
             (push (cons root allowed) sysml--project-build-answers)
             (message "Could not save the answer, which holds for this session: %s"
                      (error-message-string err))))
          allowed)))))

(defun sysml--project-build-file (name root)
  "Return the executable NAME in the `bin/' of project ROOT, or nil.
ROOT may be nil."
  (when-let* ((root)
              (candidate (expand-file-name
                          (concat "bin/" (sysml--executable-name name root)) root))
              ((file-executable-p candidate)))
    candidate))

(defun sysml--project-build (name root)
  "Return the executable NAME in the `bin/' of project ROOT, or nil.
It is nil when ROOT is nil, holds no such executable, or is not allowed
to run it; see `sysml--project-build-allowed-p'."
  (when-let* ((candidate (sysml--project-build-file name root))
              ((sysml--project-build-allowed-p root)))
    candidate))

(defun sysml--refused-project-build (name root)
  "Return the executable NAME in the `bin/' of project ROOT if it may not be run.
It may not when `sysml-project-builds' says so, or says nothing in a
session that cannot ask.  Nobody is asked."
  (when-let* ((candidate (sysml--project-build-file name root)))
    (let ((known (sysml--project-build-answer root)))
      (and (if known (not (cdr known)) noninteractive) candidate))))

(defun sysml--instead-of-project-build (name root found)
  "Return FOUND, the executable NAME to use, or nil.
Say so when it is used in place of a build project ROOT may not run."
  (when-let* ((found)
              (refused (sysml--refused-project-build name root)))
    (message "Using %s: `sysml-project-builds' does not allow %s to run" found refused))
  found)

(defun sysml--missing-executable (name root advice)
  "Return the text saying the executable NAME was not found.
A build of it project ROOT may not run is named; otherwise ADVICE, how
to get one, is given."
  (format-message
   "Could not find %s: %s, or put it on `exec-path'" name
   (if-let* ((refused (sysml--refused-project-build name root)))
       (format-message
        "the build in %s is not allowed to run; allow it in `sysml-project-builds'%s"
        (file-name-directory refused)
        (if (equal name sysml--server-executable) ", set `sysml-lsp-server-path'" ""))
     advice)))

(defun sysml--on-host (name remote)
  "Return the file name NAME as Emacs reaches it.
With REMOTE non-nil, a NAME without a remote prefix is one on the host
of `default-directory', as `executable-find' returns it there."
  (if (and remote (not (file-remote-p name)))
      (concat (file-remote-p default-directory) name)
    name))

(defun sysml--executable-find (name remote)
  "Return the executable NAME found on the variable `exec-path', or nil.
With REMOTE non-nil the path is that of the host of `default-directory',
and the name returned is the one that host knows it by, with none of
the endings of `exec-suffixes', which are this machine's.  The directory
that path ends with there in place of `exec-directory', the current
one, is not searched: it may be a checkout, whose executables run only
when allowed."
  (if-let* (((and remote))
            (host (file-remote-p default-directory)))
      ;; With no directory to search, `locate-file' searches the current one.
      (when-let* ((path (butlast (exec-path)))
                  (found (locate-file name
                                      (mapcar (lambda (dir) (concat host dir)) path)
                                      nil #'file-executable-p)))
        (file-local-name found))
    (executable-find name)))

(defun sysml--find-server (root &optional remote)
  "Return the language server executable, or nil when none is found.
ROOT is the project root to look for a build in, or nil; a build there
is used only when `sysml-project-builds' allows it.  With REMOTE
non-nil, variable `exec-path' and `sysml-lsp-server-path' are those of
the host of `default-directory', and a server found on that path is
named as that host names it."
  (cond
   (sysml-lsp-server-path
    (let ((server (sysml--on-host sysml-lsp-server-path remote)))
      (and (file-executable-p server)
           ;; A shell on another host is given the name quoted, so `~' expanded.
           (if (file-remote-p server)
               (file-local-name (expand-file-name server))
             sysml-lsp-server-path))))
   ((sysml--project-build sysml--server-executable root))
   (t (sysml--instead-of-project-build
       sysml--server-executable root
       (sysml--executable-find sysml--server-executable remote)))))

(defun sysml--missing-server (root)
  "Return the text saying no language server was found for project ROOT."
  (sysml--missing-executable
   sysml--server-executable root
   (format-message "build it with `make build' and set `sysml-lsp-server-path'")))

(defun sysml--server-command (root &optional remote)
  "Return the command to start the language server with.
ROOT and REMOTE are as for `sysml--find-server'."
  (let ((server (sysml--find-server root remote)))
    (unless server
      (user-error "%s" (sysml--missing-server root)))
    (cons server sysml-lsp-server-args)))

;;;; Bundled library documents

(defvar-local sysml-library-uri nil
  "The `sysml-stdlib:' URI of the bundled library document this buffer shows.")

(defvar-local sysml--library-server nil
  "The language server whose bundled library this buffer's text is from.")

(defun sysml-library-uri-p (uri)
  "Return non-nil when URI names a document of the bundled library.
The server reports such locations under the `sysml-stdlib' scheme; no
file on disk holds them."
  (string-prefix-p "sysml-stdlib:" uri))

(defun sysml-library-buffer (uri server fetch-text)
  "Return a read-only buffer showing the bundled library document URI of SERVER.
FETCH-TEXT is called with no arguments to return the document's text,
once per document and server: another build may bundle a different
library."
  (or (seq-find (lambda (buffer)
                  (and (equal (buffer-local-value 'sysml-library-uri buffer) uri)
                       (eq (buffer-local-value 'sysml--library-server buffer) server)))
                (buffer-list))
      (let* ((text (funcall fetch-text))
             (path (url-unhex-string (url-filename (url-generic-parse-url uri))))
             (buffer (generate-new-buffer (format "%s <library>" (file-name-nondirectory path)))))
        (with-current-buffer buffer
          (insert text)
          (if (string-suffix-p ".kerml" path) (kerml-mode) (sysml-mode))
          (setq sysml-library-uri uri
                sysml--library-server server)
          (set-buffer-modified-p nil)
          (setq buffer-read-only t)
          (goto-char (point-min)))
        buffer)))

(defun sysml-library-xref-item (buffer beg end)
  "Return an xref item for the text from BEG to END of library BUFFER.
A bundled library document has no file to name, so the item is located
in the buffer showing it; its summary is the line BEG is on.  It is not
a match: the buffer is read-only, so a replacement must pass it by."
  (with-current-buffer buffer
    (save-excursion
      (save-restriction
        (widen)
        (goto-char beg)
        (let* ((bol (line-beginning-position))
               (eol (line-end-position))
               (summary (buffer-substring bol eol)))
          (add-face-text-property (- beg bol) (- (min end eol) bol) 'xref-match t summary)
          (xref-make summary (xref-make-buffer-location buffer beg)))))))

;;;; Running elements

;; A Run or Evaluate code lens's command is the client's to carry out, by
;; running `sysml'.  This is the part of that every client shares.

(defconst sysml--tool "sysml"
  "Name of the command-line tool a Run or Evaluate lens runs.")

(defconst sysml--run-flags
  '(("action" . "-action")
    ("state" . "-state")
    ("calc" . "-calc")
    ("constraint" . "-constraint")
    ("requirement" . "-requirement"))
  "The `sysml' flag that runs each kind of element a lens names.")

(defun sysml-find-tool (server root &optional remote)
  "Return the `sysml' executable to run Run and Evaluate lenses with, or nil.
It is looked for beside the language server executable SERVER, then in
the `bin/' of the project root ROOT when `sysml-project-builds' allows
it, then on the variable `exec-path', as the VS Code extension looks.
SERVER and ROOT may be nil.  With REMOTE non-nil, SERVER and variable
`exec-path' are those of the host of `default-directory', as for
`sysml--find-server', and so is a tool found on that path."
  (or (when-let* ((server)
                  (dir (file-name-directory (sysml--on-host server remote)))
                  (sibling (expand-file-name (sysml--executable-name sysml--tool dir)
                                             dir)))
        (and (file-executable-p sibling) sibling))
      (sysml--project-build sysml--tool root)
      (sysml--instead-of-project-build sysml--tool root
                                       (sysml--executable-find sysml--tool remote))))

(defun sysml--login-args (vec)
  "Return the arguments the method of the TRAMP file name VEC logs in with.
Those that only ask for a terminal or name the shell to start there are
left out: they do not choose the machine, as in `ssh' and `sshx'."
  (seq-remove (lambda (arg)
                (or (equal arg '("-e" "none"))
                    (seq-every-p (lambda (word) (equal word "-t")) arg)
                    (seq-some (lambda (word)
                                (and (stringp word) (string-search "%l" word)))
                              arg)))
              (tramp-get-method-parameter vec 'tramp-login-args)))

(defun sysml--login-user (vec)
  "Return the account the connection of the TRAMP file name VEC logged in, or nil.
It is asked of a connection already made only, and nil when unknown."
  (when-let* (((process-live-p (tramp-get-connection-process vec)))
              (user (ignore-errors (tramp-get-remote-uid vec 'string)))
              ((not (equal user tramp-unknown-id-string))))
    user))

(defun sysml--login-port (vec program)
  "Return the port the TRAMP file name VEC is reached at with PROGRAM, or nil.
One that names none is reached at the port of its method, or at 22 when
PROGRAM is `ssh'."
  (when-let* ((port (or (tramp-file-name-port-or-default vec)
                        (and (equal (file-name-base program) "ssh") 22))))
    (format "%s" port)))

(defun sysml--ssh-login (vec program)
  "Return the user, host and port `ssh' would reach the TRAMP file name VEC with.
PROGRAM is what the method of VEC logs in with.  `ssh -G' on this machine
reads its configuration and answers without connecting.  It is nil for
another program, for a VEC reached through a hop, where `ssh' runs on
another machine, and where `ssh' does not answer."
  (when (and (equal (file-name-base program) "ssh")
             (not (tramp-file-name-hop vec)))
    (let* ((default-directory temporary-file-directory)
           (spec `(("%h" . ,(tramp-file-name-host vec))
                   ("%u" . ,(tramp-file-name-user vec))
                   ("%p" . ,(tramp-file-name-port vec))))
           ;; As TRAMP does, an argument whose value the name lacks is left out.
           (args (seq-mapcat
                  (lambda (arg)
                    (let ((words (mapcar (lambda (word)
                                           (cond ((not (stringp word)) nil)
                                                 ((assoc word spec)
                                                  (cdr (assoc word spec)))
                                                 ((string-search "%" word) nil)
                                                 (t word)))
                                         arg)))
                      (and (seq-every-p #'stringp words) words)))
                  (sysml--login-args vec))))
      (with-temp-buffer
        (when (eq 0 (ignore-errors
                      (apply #'call-process program nil '(t nil) nil "-G" args)))
          (let ((answer (mapcar (lambda (key)
                                  (goto-char (point-min))
                                  (and (re-search-forward
                                        (format "^%s \\(.+\\)$" key) nil t)
                                       (match-string 1)))
                                '("user" "hostname" "port"))))
            (and (seq-every-p #'stringp answer) answer)))))))

(defun sysml--login (file &optional logged-in)
  "Return what identifies the account the remote FILE is reached with, or nil.
It is the program its TRAMP method logs in with and the arguments of
`sysml--login-args', the domain, the hops to it, and the user, host and
port of `sysml--ssh-login'.  Where that is nil they are those FILE
names, with the port of `sysml--login-port' and, with LOGGED-IN non-nil,
the user of `sysml--login-user' for a FILE that names none.  It is nil
for a file no TRAMP method reaches, or one that logs in with no program."
  ;; A method TRAMP does not know is an error to it.
  (when-let* (((fboundp 'tramp-tramp-file-p))
              ((tramp-tramp-file-p file))
              (vec (ignore-errors (tramp-dissect-file-name file)))
              (program (ignore-errors
                         (tramp-get-method-parameter vec 'tramp-login-program))))
    `(,program
      ,(sysml--login-args vec)
      ,(tramp-file-name-domain vec)
      ,(tramp-file-name-hop vec)
      ,@(or (sysml--ssh-login vec program)
            (list (or (tramp-file-name-user vec)
                      (and logged-in (sysml--login-user vec)))
                  (tramp-file-name-host vec)
                  (sysml--login-port vec program))))))

(defun sysml--same-host-p (file other)
  "Return non-nil when the files FILE and OTHER are on the same host.
Two remote files are when they are named alike there, or reached with
the same account by methods that log in with the same program given
the same arguments, as the `ssh', `scp' and `sshx' methods of TRAMP do.
Where `ssh' does not say whom a file that names no user is of, it is of
the same account as another that names none, or as one naming the
account its own connection logged in."
  (or (equal (file-remote-p file) (file-remote-p other))
      (when-let* ((login (sysml--login file)))
        (or (equal login (sysml--login other))
            (equal (sysml--login file t) (sysml--login other t))))))

(defun sysml-run-paths (file folders)
  "Return the model paths to load when running an element declared in FILE.
When one of the workspace FOLDERS holds FILE these are all the folders,
which the server indexes together, so a name another root declares
resolves as it does in the editor; FILE alone when no folder holds it.
A folder on another host than FILE is left out: `sysml' runs on FILE's.
One of that host is named as FILE is, whatever method it was reached by."
  (let* ((host (file-remote-p file))
         (folders (mapcar (lambda (folder) (concat host (file-local-name folder)))
                          (seq-filter (lambda (folder) (sysml--same-host-p folder file))
                                      folders))))
    (if (seq-some (lambda (folder)
                    (or (string= folder file)
                        (string-prefix-p (file-name-as-directory folder) file)))
                  folders)
        folders
      (list file))))

(defun sysml--unsaved-model-buffers ()
  "Return the model buffers holding edits not yet saved to their file."
  (seq-filter (lambda (buffer)
                (with-current-buffer buffer
                  (and buffer-file-name
                       (buffer-modified-p)
                       (derived-mode-p 'sysml-base-mode))))
              (buffer-list)))

(defun sysml-run-element (kind element paths tool &optional root)
  "Run ELEMENT, an executable element of KIND, with the `sysml' executable TOOL.
KIND and ELEMENT are the kind and qualified name a Run or Evaluate lens
names, and PATHS the model paths to load; see `sysml-run-paths'.  Model
buffers are saved first, since `sysml' reads the files on disk; nothing
runs while one stays unsaved.  The output is shown in a compilation
buffer.  PATHS on another host are run there, with TOOL an executable
of that host; the command names each as that host does.  When TOOL is
nil, the error names the build the project root
ROOT may not run, if that is why."
  (let ((flag (cdr (assoc kind sysml--run-flags))))
    (unless (and flag (stringp element) (not (string-empty-p element)) paths)
      (user-error "This lens names nothing sysml can run"))
    (unless tool
      (user-error "%s" (sysml--missing-executable
                        sysml--tool root
                        (format-message "build it with `make build' beside sysml-lsp"))))
    (save-some-buffers nil (lambda () (derived-mode-p 'sysml-base-mode)))
    (when-let* ((unsaved (sysml--unsaved-model-buffers)))
      (user-error "Not run: %s not saved" (mapconcat #'buffer-name unsaved ", ")))
    ;; Run from the folder (or the file's directory) the paths name.
    (let ((default-directory (file-name-as-directory
                              (let ((path (car (last paths))))
                                (if (file-directory-p path) path (file-name-directory path))))))
      (compilation-start (mapconcat #'shell-quote-argument
                                    (append (list (file-local-name tool) flag element)
                                            (mapcar #'file-local-name paths))
                                    " ")
                         nil
                         (lambda (_mode) (format "*SysML Run: %s*" element))))))

(provide 'sysml-mode)

;;; sysml-mode.el ends here
