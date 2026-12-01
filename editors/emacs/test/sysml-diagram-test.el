;;; sysml-diagram-test.el --- Tests for sysml-diagram  -*- lexical-binding: t; -*-

;; Copyright The OpenSysML Authors
;; SPDX-License-Identifier: Apache-2.0

;;; Commentary:

;; The drawing tests feed the view buffer renderings shaped as
;; docs/reference/lsp.md documents them, stubbing the functions that talk
;; to the server.  The live tests drive a real `sysml-lsp' through the
;; client the suites run under; see sysml-test.el.

;;; Code:

(require 'ert)
;; An Emacs without image support does not preload image.el, which would
;; otherwise load mid-test and redefine the `create-image' a test stubs.
(require 'image)
(require 'sysml-diagram)
(require 'sysml-test)
(require (pcase sysml-test-client
           ('eglot 'sysml-eglot-test)
           ('lsp-mode 'sysml-lsp-test)))

(defun sysml-diagram-test--json (text)
  "Parse TEXT as `sysml-diagram' reads a server's message."
  (json-parse-string text :object-type 'plist :null-object nil :false-object :json-false))

(defun sysml-diagram-test--origin (line start end)
  "Return an origin JSON string declared on LINE, named from START to END."
  (format "{\"uri\":\"file:///m.sysml\",\"range\":{\"start\":{\"line\":%d,\"character\":0},\"end\":{\"line\":%d,\"character\":0}},\"selectionRange\":{\"start\":{\"line\":%d,\"character\":%d},\"end\":{\"line\":%d,\"character\":%d}}}"
          line (1+ line) line start line end))

(defmacro sysml-diagram-test--drawing (result &rest body)
  "Draw RESULT, a JSON string, in a view buffer and run BODY there."
  (declare (indent 1))
  `(with-temp-buffer
     (sysml-diagram-mode)
     (setq sysml-diagram--view "#tree"
           sysml-diagram--result (sysml-diagram-test--json ,result))
     (sysml-diagram--draw)
     ,@body))

(defconst sysml-diagram-test--tree
  (concat "{\"view\":\"\",\"kind\":\"tree\",\"stated\":\"no view declared\",\"form\":\"mermaid\","
          "\"artifact\":\"flowchart TD\","
          "\"nodes\":["
          "{\"id\":\"n0\",\"kind\":\"part def\",\"name\":\"Kit::Widget\",\"detail\":\"\",\"origin\":"
          (sysml-diagram-test--origin 0 9 15) "},"
          "{\"id\":\"n1\",\"kind\":\"part\",\"name\":\"cog\",\"detail\":\"Cog\",\"parent\":\"n0\",\"origin\":"
          (sysml-diagram-test--origin 1 9 12) "},"
          "{\"id\":\"n2\",\"kind\":\"part\",\"name\":\"gear\",\"detail\":\"\",\"parent\":\"n0\"}],"
          "\"edges\":[{\"from\":\"n1\",\"to\":\"n2\",\"label\":\"drives\",\"kind\":\"connection\"}],"
          "\"notices\":[\"something it could not show\"],\"version\":1}")
  "A tree rendering of a part with two children, one without an origin.")

(ert-deftest sysml-diagram-draws-a-tree ()
  (sysml-diagram-test--drawing sysml-diagram-test--tree
    (should (equal (buffer-substring-no-properties (point-min) (point-max))
                   (concat "no view declared\n\n"
                           "part def Kit::Widget\n"
                           "  part cog (Cog)\n"
                           "  part gear\n"
                           "\nEdges\n"
                           "  connection cog → gear [drives]\n"
                           "\nNot represented\n"
                           "  - something it could not show\n")))
    (should (string-match-p "#tree — tree" (format "%s" header-line-format)))))

(ert-deftest sysml-diagram-links-located-elements-only ()
  (sysml-diagram-test--drawing sysml-diagram-test--tree
    (goto-char (point-min))
    (search-forward "part cog")
    (should (get-text-property (match-beginning 0) 'sysml-diagram-origin))
    (search-forward "part gear")
    (should-not (get-text-property (match-beginning 0) 'sysml-diagram-origin))
    (should-error (sysml-diagram-visit) :type 'user-error)))

(ert-deftest sysml-diagram-keeps-the-faces-of-located-elements ()
  (sysml-diagram-test--drawing sysml-diagram-test--tree
    (goto-char (point-min))
    (search-forward "part cog (Cog)")
    (let ((line (match-beginning 0)))
      (should (eq (get-char-property line 'face) 'sysml-diagram-kind-face))
      (should (eq (get-char-property (+ line 5) 'face) 'sysml-diagram-name-face))
      (should (eq (get-char-property (+ line 9) 'face) 'sysml-diagram-detail-face))
      (should-not (get-char-property (+ line 4) 'face)))))

(ert-deftest sysml-diagram-keeps-the-last-rendering-when-one-fails ()
  (sysml-diagram-test--drawing sysml-diagram-test--tree
    (sysml-diagram--settle (current-buffer) nil "parse error")
    (should (string-match-p "part cog" (buffer-string)))
    (should (string-match-p "stale: parse error" (format "%s" header-line-format)))
    (goto-char (point-min))
    (search-forward "part cog")
    (should (equal (get-text-property (match-beginning 0) 'face)
                   '(sysml-diagram-stale-face sysml-diagram-kind-face)))
    (sysml-diagram--settle (current-buffer) (sysml-diagram-test--json sysml-diagram-test--tree) nil)
    (should-not (string-match-p "stale" (format "%s" header-line-format)))))

(ert-deftest sysml-diagram-draws-a-table ()
  (sysml-diagram-test--drawing
      (concat "{\"view\":\"\",\"kind\":\"table\",\"stated\":\"\",\"form\":\"markdown\",\"artifact\":\"\","
              "\"nodes\":[],\"edges\":[],\"columns\":[\"Element\",\"Kind\"],"
              "\"rows\":[{\"cells\":[\"Widget\",\"part def\"],\"origin\":" (sysml-diagram-test--origin 0 9 15) "},"
              "{\"cells\":[\"cog\",\"part\"]}],\"notices\":[],\"version\":1}")
    (should (equal (buffer-substring-no-properties (point-min) (point-max))
                   "Element  Kind\n-------  --------\nWidget   part def\ncog      part\n"))
    (goto-char (point-min))
    (search-forward "Widget")
    (should (get-text-property (match-beginning 0) 'sysml-diagram-origin))))

(defconst sysml-diagram-test--matrix
  (concat "{\"view\":\"\",\"kind\":\"matrix\",\"stated\":\"\",\"form\":\"markdown\","
          "\"artifact\":\"| Source / Target | Cog |\","
          "\"nodes\":[],\"edges\":[],\"columns\":[\"Source / Target\",\"Cog\"],"
          "\"rows\":[{\"cells\":[\"Widget\",\"part\"],\"origin\":" (sysml-diagram-test--origin 0 9 15) "}],"
          "\"notices\":[],\"version\":1}")
  "A matrix rendering: relationship sources as rows, targets as columns.")

(ert-deftest sysml-diagram-draws-a-matrix ()
  (sysml-diagram-test--drawing sysml-diagram-test--matrix
    (should (equal (buffer-substring-no-properties (point-min) (point-max))
                   "Source / Target  Cog\n---------------  ----\nWidget           part\n"))
    (goto-char (point-min))
    (search-forward "Widget")
    (should (get-text-property (match-beginning 0) 'sysml-diagram-origin))))

(ert-deftest sysml-diagram-image-refuses-a-matrix ()
  (let ((source (generate-new-buffer " *model*")))
    (unwind-protect
        (with-temp-buffer
          (sysml-diagram-mode)
          (setq sysml-diagram--source source
                sysml-diagram--view "#matrix:Kit::Widget")
          (cl-letf (((symbol-function 'display-images-p) (lambda (&rest _) t))
                    ((symbol-function 'image-type-available-p) (lambda (&rest _) t))
                    ((symbol-function 'executable-find) (lambda (&rest _) "/bin/mmdc"))
                    ((symbol-function 'sysml-diagram--text-document) #'ignore)
                    ((symbol-function 'sysml-diagram--request-sync)
                     (lambda (&rest _) (sysml-diagram-test--json sysml-diagram-test--matrix)))
                    ((symbol-function 'sysml-diagram--mermaid-to-svg)
                     (lambda (&rest _) (ert-fail "a matrix was sent to Mermaid"))))
            (let ((err (should-error (sysml-diagram-image) :type 'user-error)))
              (should (string-match-p "matrix" (cadr err))))))
      (kill-buffer source))))

(defun sysml-diagram-test--image-spec (limit)
  "Return the image spec `sysml-diagram-image' inserts with `max-image-size' LIMIT.
The image buffer is shown on a 400x300 frame other than the selected
one, drawn at a scale factor of 2 as at a HiDPI output scale, and must
be in `special-mode' by then for a mode-based `display-buffer-alist'
rule to place it.  The spec is built without librsvg, which a batch
Emacs may lack."
  (let ((source (generate-new-buffer " *model*"))
        (window-frame (symbol-function 'window-frame))
        (frame-pixel-width (symbol-function 'frame-pixel-width))
        (frame-pixel-height (symbol-function 'frame-pixel-height)))
    (unwind-protect
        (with-temp-buffer
          (sysml-diagram-mode)
          (setq sysml-diagram--source source
                sysml-diagram--view "#tree")
          (cl-letf (((symbol-function 'display-images-p) (lambda (&rest _) t))
                    ((symbol-function 'image-type-available-p) (lambda (&rest _) t))
                    ((symbol-function 'executable-find) (lambda (&rest _) "/bin/mmdc"))
                    ((symbol-function 'sysml-diagram--text-document) #'ignore)
                    ((symbol-function 'lsp-request)
                     (lambda (&rest _) (sysml-diagram-test--json sysml-diagram-test--tree)))
                    ((symbol-function 'sysml-diagram--mermaid-to-svg)
                     (lambda (&rest _) "<svg width=\"1\" height=\"1\"/>"))
                    ((symbol-function 'create-image)
                     (lambda (data type _data-p &rest props)
                       `(image :type ,type :data ,data ,@props)))
                    ((symbol-function 'pop-to-buffer)
                     (lambda (buffer &rest _)
                       (should (buffer-match-p '(major-mode . special-mode) buffer))))
                    ((symbol-function 'get-buffer-window) (lambda (&rest _) 'image-window))
                    ((symbol-function 'window-frame)
                     (lambda (&optional window)
                       (if (eq window 'image-window) 'image-frame (funcall window-frame window))))
                    ((symbol-function 'frame-pixel-width)
                     (lambda (&optional frame)
                       (if (eq frame 'image-frame) 400 (funcall frame-pixel-width frame))))
                    ((symbol-function 'frame-pixel-height)
                     (lambda (&optional frame)
                       (if (eq frame 'image-frame) 300 (funcall frame-pixel-height frame))))
                    ((symbol-function 'frame-scale-factor)
                     (lambda (&optional frame) (if (eq frame 'image-frame) 2.0 1.0))))
            ;; An Emacs without image support does not declare it special.
            (dlet ((max-image-size limit))
              (sysml-diagram-image))
            (with-current-buffer (format "*SysML Image: %s*" (buffer-name source))
              (prog1 (get-text-property (point-min) 'display)
                (kill-buffer)))))
      (kill-buffer source))))

(ert-deftest sysml-diagram-image-fits-within-the-image-size-limit ()
  (let ((spec (sysml-diagram-test--image-spec 1000)))
    (should (equal (image-property spec :max-width) 500))
    (should (equal (image-property spec :max-height) 500)))
  (let ((spec (sysml-diagram-test--image-spec 10.0)))
    (should (equal (image-property spec :max-width) 2000))
    (should (equal (image-property spec :max-height) 1500)))
  (should-not (image-property (sysml-diagram-test--image-spec t) :max-width)))

(ert-deftest sysml-diagram-asks-mermaid-for-an-svg-librsvg-draws ()
  (let* ((args (make-temp-file "sysml-mmdc-args"))
         (config (make-temp-file "sysml-mmdc-config"))
         (mmdc (make-temp-file "sysml-mmdc" nil nil
                               (concat "#!/bin/sh\n"
                                       "echo \"$@\" > " (shell-quote-argument args) "\n"
                                       "while [ \"$1\" != -c ]; do shift; done\n"
                                       "cp \"$2\" " (shell-quote-argument config) "\n"
                                       "while [ \"$1\" != -o ]; do shift; done\n"
                                       "echo '<svg id=\"v\"><text>a &amp;#58; &amp;quot;b&amp;quot;</text></svg>' > \"$2\"\n"))))
    (unwind-protect
        (progn
          (set-file-modes mmdc #o755)
          (should (equal (sysml-diagram--mermaid-to-svg mmdc "flowchart TD")
                         "<svg xml:space=\"preserve\" id=\"v\"><text>a &#58; &quot;b&quot;</text></svg>\n"))
          (should (string-match-p "-c [^ ]+\\.json" (with-temp-buffer
                                                     (insert-file-contents args)
                                                     (buffer-string))))
          ;; Mermaid's default neo look takes librsvg minutes to draw on a large view.
          (should (equal (plist-get (json-parse-string (with-temp-buffer
                                                         (insert-file-contents config)
                                                         (buffer-string))
                                                       :object-type 'plist)
                                    :look)
                         "classic")))
      (delete-file args)
      (delete-file config)
      (delete-file mmdc))))

(defconst sysml-diagram-test--library-uri
  "sysml-stdlib:/Kernel%20Libraries/Kernel%20Data%20Type%20Library/ScalarValues.kerml"
  "Where the bundled library declares ScalarValues.")

(ert-deftest sysml-diagram-visits-a-library-declaration ()
  (let ((source (generate-new-buffer " *model*"))
        (other (generate-new-buffer " *other model*"))
        requests visited elsewhere)
    (unwind-protect
        (cl-letf (((symbol-function 'sysml-diagram--library-buffer)
                   (lambda (client uri)
                     (should (eq client sysml-test-client))
                     (sysml-library-buffer
                      uri (if (eq (current-buffer) other) 'other-server 'server)
                      (lambda ()
                        (push (list uri (current-buffer)) requests)
                        "standard library package ScalarValues {\n\tdatatype Integer;\n}\n")))))
          (with-temp-buffer
            (sysml-diagram-mode)
            (setq sysml-diagram--source source
                  sysml-diagram--client sysml-test-client)
            (let ((origin (sysml-diagram-test--json
                           (format "{\"uri\":\"%s\",\"range\":{\"start\":{\"line\":1,\"character\":1},\"end\":{\"line\":2,\"character\":0}},\"selectionRange\":{\"start\":{\"line\":1,\"character\":10},\"end\":{\"line\":1,\"character\":17}}}"
                                   sysml-diagram-test--library-uri)))
                  (view (current-buffer)))
              (sysml-diagram--visit origin)
              (setq visited (current-buffer))
              (should-not (buffer-file-name visited))
              (should (equal (buffer-name visited) "ScalarValues.kerml <library>"))
              (should (derived-mode-p 'kerml-mode))
              (should buffer-read-only)
              (should (equal sysml-library-uri sysml-diagram-test--library-uri))
              (should (looking-at-p "Integer;"))
              ;; A second visit shows the same buffer without asking again.
              (with-current-buffer view
                (sysml-diagram--visit origin))
              (should (eq (current-buffer) visited))
              (should (equal requests (list (list sysml-diagram-test--library-uri source))))
              ;; Another server's library is its own: its text is asked of it.
              (with-current-buffer view
                (setq sysml-diagram--source other)
                (sysml-diagram--visit origin))
              (setq elsewhere (seq-find (lambda (buffer)
                                          (eq (buffer-local-value 'sysml--library-server buffer)
                                              'other-server))
                                        (buffer-list)))
              (should elsewhere)
              (should-not (eq elsewhere visited))
              (should (= (length requests) 2))
              (should (equal (car requests) (list sysml-diagram-test--library-uri other))))))
      (kill-buffer source)
      (kill-buffer other)
      (dolist (buffer (list visited elsewhere))
        (when (buffer-live-p buffer)
          (kill-buffer buffer))))))

(ert-deftest sysml-diagram-visits-a-file-as-the-model-buffer-names-it ()
  (let ((file (sysml-test--fixture "part def A;\n"))
        (source (generate-new-buffer " *model*"))
        decoded-in)
    (unwind-protect
        (cl-letf (((symbol-function 'sysml-diagram--path)
                   (lambda (_client _uri) (setq decoded-in (current-buffer)) file)))
          (with-temp-buffer
            (sysml-diagram-mode)
            (setq sysml-diagram--source source
                  sysml-diagram--client sysml-test-client)
            (sysml-diagram--visit (sysml-diagram-test--json (sysml-diagram-test--origin 0 9 10)))
            (should (eq decoded-in source))
            (should (equal buffer-file-name file))
            (should (looking-at-p "A;"))))
      (kill-buffer source)
      (when-let* ((visited (find-buffer-visiting file)))
        (kill-buffer visited))
      (delete-directory (file-name-directory file) t))))

(ert-deftest sysml-diagram-says-when-nothing-is-shown ()
  (sysml-diagram-test--drawing
      "{\"view\":\"\",\"kind\":\"state\",\"stated\":\"\",\"form\":\"mermaid\",\"artifact\":\"\",\"nodes\":[],\"edges\":[],\"notices\":[],\"version\":1}"
    (should (string-match-p "Nothing this view exposes" (buffer-string)))))

(ert-deftest sysml-diagram-shows-the-text-form-verbatim ()
  (with-temp-buffer
    (sysml-diagram-mode)
    (setq sysml-diagram--view "#tree"
          sysml-diagram--form "text"
          sysml-diagram--result (sysml-diagram-test--json
                                 "{\"view\":\"\",\"kind\":\"tree\",\"stated\":\"\",\"form\":\"text\",\"artifact\":\"part def A\\n  part b\\n\",\"nodes\":[],\"edges\":[],\"notices\":[\"x\"],\"version\":1}"))
    (sysml-diagram--draw)
    (should (equal (buffer-substring-no-properties (point-min) (point-max)) "part def A\n  part b\n"))))

(defconst sysml-diagram-test--text-form
  (concat "action rendering (no view declared; rendering the loaded documents directly)\n\n"
          "calc def Banner\n  result\n    \"Week one:\n\nWeek two:\n  done\"\n  out ^result\n\n"
          "not represented:\n  - part def P::After is no action; an action rendering does not show it\n")
  "The text form of an action view whose result literal mimics a section.")

(defun sysml-diagram-test--draw-text-form (tree)
  "Draw `sysml-diagram-test--text-form' in a view buffer, its node tree TREE."
  (sysml-diagram-mode)
  (setq sysml-diagram--view "#action"
        sysml-diagram--form "text"
        sysml-diagram--result (list :view "" :kind "action" :stated "" :form "text"
                                    :artifact sysml-diagram-test--text-form :textTree tree
                                    :nodes [] :edges [] :notices [] :version 1))
  (sysml-diagram--draw))

(defun sysml-diagram-test--face-at (needle)
  "Return the face at the first NEEDLE in the current buffer."
  (goto-char (point-min))
  (search-forward needle)
  (get-text-property (match-beginning 0) 'face))

(ert-deftest sysml-diagram-highlights-the-text-form-tree-as-sysml ()
  (with-temp-buffer
    (sysml-diagram-test--draw-text-form '(:start 2 :end 9))
    (should (eq (sysml-diagram-test--face-at "calc def") 'sysml-declaration-keyword-face))
    (should (eq (sysml-diagram-test--face-at "Banner") 'sysml-declaration-name-face))
    (should (sysml-diagram-test--face-at "out ^result"))
    (dolist (prose '("action rendering" "no view declared" "not represented" "is no action"))
      (should-not (sysml-diagram-test--face-at prose)))))

(ert-deftest sysml-diagram-leaves-a-text-form-without-a-tree-plain ()
  (with-temp-buffer
    (sysml-diagram-test--draw-text-form nil)
    (should-not (sysml-diagram-test--face-at "calc def"))))

(ert-deftest sysml-diagram-defaults-to-the-one-declared-view ()
  (should (equal (sysml-diagram--default-view '(("V::a" "a" t nil) ("#tree" "t" t nil))) "V::a"))
  (should (equal (sysml-diagram--default-view '(("V::a" "a" t nil) ("V::b" "b" t nil) ("#tree" "t" t nil)))
                 "#tree"))
  (should (equal (sysml-diagram--default-view '(("V::s" "s" nil "no") ("#tree" "t" t nil))) "#tree"))
  (should (equal (sysml-diagram--default-view '(("#tree" "t" t nil))) "#tree")))

(ert-deftest sysml-diagram-offers-the-pseudo-views-the-server-lists ()
  (cl-letf (((symbol-function 'sysml-diagram--request-sync)
             (lambda (_source _method _params)
               (sysml-diagram-test--json
                "{\"views\":[{\"name\":\"V::a\",\"kind\":\"general\",\"supported\":true}],\"pseudoViews\":[\"#matrix\",\"#tree\"]}"))))
    (should (equal (sysml-diagram--views (current-buffer))
                   '(("V::a" "V::a — general" t nil)
                     ("#matrix" "matrix (no view declared)" t nil)
                     ("#tree" "Model tree (no view declared)" t nil))))))

(ert-deftest sysml-diagram-offers-the-historical-pseudo-views-otherwise ()
  (cl-letf (((symbol-function 'sysml-diagram--request-sync)
             (lambda (_source _method _params) (sysml-diagram-test--json "{\"views\":[]}"))))
    (should (equal (mapcar #'car (sysml-diagram--views (current-buffer)))
                   '("#tree" "#interconnection" "#state" "#action" "#table")))))

(ert-deftest sysml-diagram-refuses-an-undrawable-view ()
  (cl-letf (((symbol-function 'sysml-diagram--views)
             (lambda (_) '(("V::seq" "V::seq — sequence" nil "sequence is not supported")
                           ("#tree" "Model tree" t nil))))
            ((symbol-function 'completing-read) (lambda (&rest _) "V::seq — sequence")))
    (should-error (sysml-diagram--read-view (current-buffer)) :type 'user-error)))

(ert-deftest sysml-diagram-listens-for-changes ()
  (should (memq #'sysml-diagram--on-changed sysml-lsp-render-changed-functions))
  (should (memq #'sysml-diagram--on-changed sysml-eglot-render-changed-functions)))

(ert-deftest sysml-diagram-show-needs-a-model-buffer ()
  (with-temp-buffer
    (fundamental-mode)
    (should-error (sysml-diagram-show) :type 'user-error)))

;;;; Live server

(defun sysml-diagram-test--shown (source)
  "Show SOURCE's view and wait for its first rendering; return the view buffer."
  (with-current-buffer source
    (sysml-diagram-show))
  (let ((buffer (buffer-local-value 'sysml-diagram--buffer source)))
    (sysml-test--wait (lambda () (buffer-local-value 'sysml-diagram--result buffer)))
    buffer))

(ert-deftest sysml-diagram-live-renders-visits-and-follows ()
  (sysml-test--with-session
      (sysml-test--fixture "package P {\n    part def Engine {\n        attribute power;\n    }\n}\n")
    (let ((source (current-buffer))
          (buffer (sysml-diagram-test--shown (current-buffer))))
      (unwind-protect
          (progn
            (with-current-buffer buffer
              (should (string-match-p "part def P::Engine" (buffer-string)))
              (should (string-match-p "  attribute power" (buffer-string))))
            ;; Point in the model highlights the innermost declaration holding it.
            (with-current-buffer source
              (goto-char (point-min))
              (search-forward "power")
              (sysml-diagram--source-moved))
            (with-current-buffer buffer
              (should (string-match-p "attribute power"
                                      (buffer-substring (overlay-start sysml-diagram--highlight)
                                                        (overlay-end sysml-diagram--highlight)))))
            ;; Visiting an element selects its name in the model.
            (with-current-buffer buffer
              (goto-char (point-min))
              (search-forward "part def P::Engine")
              (backward-char 2)
              (sysml-diagram-visit))
            (should (eq (current-buffer) source))
            (should (looking-at-p "Engine")))
        (kill-buffer buffer)))))

(defun sysml-diagram-test--render (buffer view)
  "Render VIEW in the view BUFFER and return its text once it is drawn."
  (with-current-buffer buffer
    (setq sysml-diagram--view view
          sysml-diagram--result nil)
    (sysml-diagram-refresh)
    (sysml-test--wait (lambda () (or sysml-diagram--result sysml-diagram--error)))
    (should-not sysml-diagram--error)
    (buffer-substring-no-properties (point-min) (point-max))))

(ert-deftest sysml-diagram-live-renders-an-action-flow ()
  (sysml-test--with-session
      (sysml-test--fixture
       (concat "action def Drive {\n"
               "    first start;\n"
               "    then action unlock;\n"
               "    then decide d;\n"
               "    if true then go;\n"
               "    else stay;\n"
               "    action go;\n"
               "    action stay;\n"
               "    first go then done;\n"
               "    first stay then done;\n"
               "}\n"))
    (let ((buffer (sysml-diagram-test--shown (current-buffer))))
      (unwind-protect
          (let ((text (sysml-diagram-test--render buffer "#action")))
            (should (string-match-p "^action def Drive$" text))
            (should (string-match-p "^  decision d$" text))
            (should (string-match-p "^  succession start → unlock$" text))
            (should (string-match-p "^  succession d → go \\[\\[true\\]\\]$" text))
            (should (string-match-p "^  succession d → stay \\[else\\]$" text))
            (should (string-match-p "^  succession stay → done$" text)))
        (kill-buffer buffer)))))

(ert-deftest sysml-diagram-live-highlights-the-text-form-tree ()
  (sysml-test--with-session
      (sysml-test--fixture
       (concat "package P {\n"
               "    calc def Banner {\n"
               "        \"Week one:\n\nWeek two:\n  done\"\n"
               "    }\n"
               "    part def After;\n"
               "}\n"))
    (let ((buffer (sysml-diagram-test--shown (current-buffer))))
      (unwind-protect
          (with-current-buffer buffer
            (setq sysml-diagram--form "text")
            (sysml-diagram-test--render buffer "#action")
            (should (eq (sysml-diagram-test--face-at "calc def") 'sysml-declaration-keyword-face))
            (should (sysml-diagram-test--face-at "out ^result"))
            (should-not (sysml-diagram-test--face-at "is no action")))
        (kill-buffer buffer)))))

(ert-deftest sysml-diagram-live-renders-a-declared-sequence-view ()
  (sysml-test--with-session
      (sysml-test--fixture
       (concat "package Talk {\n"
               "    item def Ping;\n"
               "    occurrence def Exchange {\n"
               "        part caller {\n"
               "            event occurrence sent;\n"
               "        }\n"
               "        part callee {\n"
               "            event occurrence received;\n"
               "        }\n"
               "        message ping of Ping from caller.sent to callee.received;\n"
               "    }\n"
               "}\n"
               "package Views {\n"
               "    private import StandardViewDefinitions::*;\n"
               "    view exchange : SequenceView {\n"
               "        expose Talk::Exchange;\n"
               "    }\n"
               "}\n"))
    (let ((source (current-buffer))
          (buffer (sysml-diagram-test--shown (current-buffer))))
      (unwind-protect
          (progn
            ;; The declared view is drawable, and so is the document as a sequence.
            (let ((views (sysml-diagram--views source)))
              (should (equal (nth 2 (assoc "Views::exchange" views)) t))
              (should (assoc "#sequence" views)))
            (let ((text (sysml-diagram-test--render buffer "Views::exchange")))
              (should (string-match-p "^part caller$" text))
              (should (string-match-p "^part callee$" text))
              (should (string-match-p "^  message sent → received \\[ping of Ping\\]$" text))))
        (kill-buffer buffer)))))

(ert-deftest sysml-diagram-live-redraws-on-change ()
  (sysml-test--with-session (sysml-test--fixture "package P {\n    part def A;\n}\n")
    (let ((source (current-buffer))
          (buffer (sysml-diagram-test--shown (current-buffer))))
      (unwind-protect
          (progn
            (with-current-buffer source
              (goto-char (point-min))
              (search-forward "part def A;")
              (insert "\n    part def Added;"))
            (sysml-test--wait
             (lambda () (with-current-buffer buffer (string-match-p "P::Added" (buffer-string))))))
        (kill-buffer buffer)))))

(ert-deftest sysml-diagram-live-reports-a-failed-render ()
  (sysml-test--with-session (sysml-test--fixture "package P {\n    part def A;\n}\n")
    (let ((buffer (sysml-diagram-test--shown (current-buffer))))
      (unwind-protect
          (with-current-buffer buffer
            (setq sysml-diagram--view "#nosuch")
            (sysml-diagram-refresh)
            (sysml-test--wait (lambda () sysml-diagram--error))
            (should (string-match-p "no pseudo-view" sysml-diagram--error))
            (should (string-match-p "P::A" (buffer-string))))
        (kill-buffer buffer)))))

(provide 'sysml-diagram-test)

;;; sysml-diagram-test.el ends here
