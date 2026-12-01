;;; sysml-eglot-test.el --- Tests for sysml-eglot  -*- lexical-binding: t; -*-

;; Copyright The OpenSysML Authors
;; SPDX-License-Identifier: Apache-2.0

;;; Commentary:

;; Needs Eglot 1.20 or later on `load-path'.  The live tests drive
;; `bin/sysml-lsp'; see sysml-test.el.

;;; Code:

(require 'ert)
(require 'sysml-eglot)
(require 'sysml-test)

;;;; Registration

(ert-deftest sysml-eglot-registers-the-server ()
  (should (eq (alist-get '(sysml-mode kerml-mode) eglot-server-programs nil nil #'equal)
              #'sysml-eglot--server-command)))

;;;; Server resolution

(defmacro sysml-eglot-test--with-project-build (root exe &rest body)
  "Run BODY with ROOT bound to a fresh project and EXE to its `bin/sysml-lsp'.
The user has allowed the project's build to be run."
  (declare (indent 2))
  `(let* ((,root (file-name-as-directory (make-temp-file "proj" t)))
          (,exe (expand-file-name "bin/sysml-lsp" ,root))
          (sysml-project-builds (list (cons ,root t))))
     (unwind-protect
         (progn
           (make-directory (file-name-directory ,exe))
           (write-region "" nil ,exe)
           (set-file-modes ,exe #o755)
           ,@body)
       (delete-directory ,root t))))

(ert-deftest sysml-eglot-prefers-the-configured-path ()
  (sysml-eglot-test--with-project-build root _exe
    (let* ((configured (make-temp-file "sysml-lsp"))
           (sysml-lsp-server-path configured)
           (sysml-lsp-server-args nil))
      (unwind-protect
          (progn
            (set-file-modes configured #o755)
            (should (equal (sysml-eglot--server-command nil (cons 'transient root))
                           (list configured))))
        (delete-file configured)))))

(ert-deftest sysml-eglot-refuses-a-configured-path-that-is-not-executable ()
  (let ((sysml-lsp-server-path "/nonexistent/sysml-lsp")
        (current-prefix-arg nil))
    (should-error (sysml-eglot--server-command) :type 'user-error)
    ;; Not the bare name: Eglot would start another server from `exec-path'.
    (should-error (sysml-eglot--server-command t) :type 'user-error)))

(ert-deftest sysml-eglot-offers-a-stale-configured-path-to-the-prefix-prompt ()
  (let ((sysml-lsp-server-path "/nonexistent/sysml-lsp")
        (sysml-lsp-server-args '("-strict"))
        (current-prefix-arg '(4)))
    (should (equal (sysml-eglot--server-command t)
                   '("/nonexistent/sysml-lsp" "-strict")))
    (should-error (sysml-eglot--server-command) :type 'user-error)))

(ert-deftest sysml-eglot-prompts-past-a-stale-configured-path ()
  (let* ((file (sysml-test--fixture "package P;\n"))
         (buffer (find-file-noselect file))
         (sysml-lsp-server-path "/nonexistent/sysml-lsp")
         (sysml-lsp-server-args nil)
         (current-prefix-arg '(4))
         offered)
    (unwind-protect
        (with-current-buffer buffer
          (cl-letf (((symbol-function 'read-shell-command)
                     (lambda (_prompt initial &rest _)
                       (setq offered initial)
                       "/opt/other/sysml-lsp -strict")))
            (should (equal (nth 3 (eglot--guess-contact t))
                           '("/opt/other/sysml-lsp" "-strict"))))
          (should (equal offered "/nonexistent/sysml-lsp")))
      (kill-buffer buffer)
      (delete-directory (file-name-directory file) t))))

(ert-deftest sysml-eglot-leaves-a-missing-server-to-the-prompt-when-interactive ()
  (let* ((empty (file-name-as-directory (make-temp-file "empty" t)))
         (sysml-lsp-server-path nil)
         (sysml-lsp-server-args '("-strict"))
         (exec-path nil))
    (unwind-protect
        (progn
          (should (equal (sysml-eglot--server-command t (cons 'transient empty))
                         '("sysml-lsp" "-strict")))
          (should-error (sysml-eglot--server-command nil (cons 'transient empty))
                        :type 'user-error))
      (delete-directory empty t))))

(ert-deftest sysml-eglot-names-a-remote-build-as-its-host-does ()
  (sysml-test--with-remote-host root _path
    (let ((exe (expand-file-name "bin/sysml-lsp" root))
          (sysml-lsp-server-path nil)
          (sysml-lsp-server-args nil))
      (should (file-remote-p exe))
      (sysml-test--executable exe)
      ;; The answer on record for the same directory of this machine is not its.
      (let ((sysml-project-builds (list (cons (file-local-name root) t))))
        (should-error (sysml-eglot--server-command nil (cons 'transient root))
                      :type 'user-error))
      (let ((sysml-project-builds (list (cons root t))))
        (should (equal (sysml-eglot--server-command nil (cons 'transient root))
                       (list 'sysml-eglot-project-server (file-local-name exe)
                             :project-root root)))))))

(ert-deftest sysml-eglot-finds-the-tool-on-the-host-of-a-remote-buffer ()
  ;; A process that names no server on that host, as one reached over a
  ;; socket: the server is looked up again, on that host.
  (sysml-test--with-remote-host root path
    (dolist (f '("sysml-lsp" "sysml"))
      (sysml-test--executable (expand-file-name f path)))
    (let ((default-directory root)
          (sysml-lsp-server-path nil)
          (exec-path nil))
      (cl-letf (((symbol-function 'jsonrpc--process) #'ignore))
        (should (equal (sysml-eglot--find-tool 'server (list root))
                       (concat (file-remote-p root) (expand-file-name "sysml" path)))))
      (should (equal (sysml-eglot--server-command nil (cons 'transient root))
                     (list (expand-file-name "sysml-lsp" path)))))))

;; Eglot sends a remote server every folder by its host-local name, so a
;; folder read back from that name looks like one on the server's host.
(ert-deftest sysml-eglot-leaves-out-a-folder-of-this-machine-for-a-remote-file ()
  (sysml-test--with-remote-host root path
    (let* ((host (file-remote-p root))
           (shared (concat host path))
           (file (expand-file-name "m.sysml" root)))
      (cl-letf (((symbol-function 'eglot-current-server) (lambda () 'server))
                ((symbol-function 'eglot--project) (lambda (_) (cons 'transient root)))
                ((symbol-function 'eglot--trueroot) #'ignore)
                ((symbol-function 'project-external-roots)
                 (lambda (_) (list "/only-local/" shared))))
        (let ((folders (sysml-eglot--folders 'server)))
          (should (equal (mapcar #'file-remote-p folders) (list host nil host)))
          (should (equal (mapcar #'file-local-name (sysml-run-paths file folders))
                         (mapcar #'directory-file-name
                                 (list (file-local-name root) path)))))))))

(ert-deftest sysml-eglot-names-a-folder-reached-by-another-method-as-the-project ()
  (sysml-test--with-remote-host root path
    ;; A second method that logs in as the first does: the same host.
    (add-to-list 'tramp-methods
                 (cons "sysmlmock2" (cdr (assoc "sysmlmock" tramp-methods))))
    (let ((host (file-remote-p root))
          (file (expand-file-name "m.sysml" root)))
      (cl-letf (((symbol-function 'eglot-current-server) (lambda () 'server))
                ((symbol-function 'eglot--project) (lambda (_) (cons 'transient root)))
                ((symbol-function 'eglot--trueroot) #'ignore)
                ((symbol-function 'project-external-roots)
                 (lambda (_) (list (format "/sysmlmock2:%s:%s" (system-name) path)))))
        (let ((folders (sysml-eglot--folders 'server)))
          (should (equal (mapcar #'file-remote-p folders) (list host host)))
          (should (equal (sysml-run-paths file folders) folders)))))))

(ert-deftest sysml-eglot-finds-the-tool-beside-a-remote-server-that-is-running ()
  ;; The server entered at the prompt of C-u M-x eglot for a model on another
  ;; host: TRAMP runs the command Eglot makes of it, and keeps it.
  (sysml-test--with-remote-host root path
    (let* ((host (file-remote-p root))
           (chosen (file-name-as-directory (make-temp-file "chosen dir" t)))
           (default-directory root)
           (sysml-lsp-server-path nil)
           (exec-path nil)
           process)
      (unwind-protect
          (progn
            ;; The installation found by default is not the one entered.
            (dolist (f '("sysml-lsp" "sysml"))
              (sysml-test--executable (expand-file-name f path)))
            (sysml-test--executable (expand-file-name "sysml-lsp" chosen)
                                    "#!/bin/sh\nexec sleep 60\n")
            (sysml-test--executable (expand-file-name "sysml" chosen))
            (setq process (make-process
                           :name "sysml-lsp" :noquery t :file-handler t
                           :connection-type 'pipe
                           :command (eglot--cmd (list (expand-file-name "sysml-lsp" chosen)
                                                      "-strict"))))
            ;; That installation is on the other host alone, as far as Emacs sees.
            (cl-letf* (((symbol-function 'jsonrpc--process) (lambda (_) process))
                       (executable-p (symbol-function 'file-executable-p))
                       ((symbol-function 'file-executable-p)
                        (lambda (file)
                          (and (or (file-remote-p file)
                                   (not (string-prefix-p chosen file)))
                               (funcall executable-p file)))))
              (should (equal (sysml-eglot--find-tool 'server (list root))
                             (concat host (expand-file-name "sysml" chosen))))))
        (when process (delete-process process))
        (delete-directory chosen t)))))

(ert-deftest sysml-eglot-finds-a-remote-server-named-from-the-project-root ()
  ;; Eglot starts the server in the project root: a relative name is one there.
  (sysml-test--with-remote-host root _path
    (let ((default-directory (file-remote-p root))
          (sysml-lsp-server-path nil)
          (exec-path nil))
      (dolist (f '("sysml-lsp" "sysml"))
        (sysml-test--executable (expand-file-name (concat "tools/" f) root)))
      (dolist (entered '("./tools/sysml-lsp" "tools/sysml-lsp"))
        (cl-letf (((symbol-function 'jsonrpc--process) #'ignore)
                  ((symbol-function 'sysml-eglot--remote-program)
                   (lambda (_) entered)))
          (should (equal (sysml-eglot--running-server 'server root)
                         (file-local-name (expand-file-name "tools/sysml-lsp" root))))
          (should (equal (sysml-eglot--find-tool 'server (list root))
                         (expand-file-name "tools/sysml" root))))))))

(ert-deftest sysml-eglot-names-a-remote-home-directory-entered-at-the-prompt ()
  ;; Eglot quotes the command for the shell of the other host, which then
  ;; does not expand `~': the program is named in full before it is started.
  (sysml-test--with-remote-host root _path
    (let* ((host (file-remote-p root))
           (home (file-local-name (expand-file-name (concat host "~/"))))
           (project (cons 'transient root))
           started)
      (should (file-name-absolute-p home))
      (should-not (string-prefix-p "~" home))
      (cl-letf (((symbol-function 'eglot--connect)
                 (lambda (_modes _project _class contact &rest _)
                   (setq started contact))))
        (eglot '(sysml-mode) project 'eglot-lsp-server
               '("~/tools/sysml-lsp" "-strict") '("sysml"))
        (should (equal started (list (concat home "tools/sysml-lsp") "-strict")))
        ;; The home directory of another account of that host, when it has one.
        (eglot '(sysml-mode) project 'eglot-lsp-server
               '("~root/tools/sysml-lsp") '("sysml"))
        (should (equal started
                       (list (concat (file-local-name
                                      (expand-file-name (concat host "~root/")))
                                     "tools/sysml-lsp"))))
        (should-not (string-search "~" (car started)))
        ;; An account this machine does not have is one of that host all the same.
        (cl-letf* ((ask (symbol-function 'tramp-sh-handle-get-home-directory))
                   ((symbol-function 'tramp-sh-handle-get-home-directory)
                    (lambda (vec &optional user)
                      (if (equal user "sysml-far-only")
                          "/home/sysml-far-only"
                        (funcall ask vec user)))))
          (should-not (file-name-absolute-p "~sysml-far-only/x"))
          (eglot '(sysml-mode) project 'eglot-lsp-server
                 '("~sysml-far-only/tools/sysml-lsp" "-strict") '("sysml"))
          (should (equal started
                         '("/home/sysml-far-only/tools/sysml-lsp" "-strict")))
          (eglot '(sysml-mode) project 'eglot-lsp-server
                 '("~sysml-far-only") '("sysml"))
          (should (equal started '("/home/sysml-far-only"))))
        (eglot '(sysml-mode) project 'eglot-lsp-server
               '("~sysml-no-such-account/sysml-lsp") '("sysml"))
        (should (equal started '("~sysml-no-such-account/sysml-lsp")))
        ;; One of this machine, and a program not of the home directory, are left.
        (eglot '(sysml-mode) (cons 'transient temporary-file-directory)
               'eglot-lsp-server '("~/tools/sysml-lsp") '("sysml"))
        (should (equal started '("~/tools/sysml-lsp")))
        (eglot '(sysml-mode) project 'eglot-lsp-server
               '("/tools/sysml-lsp") '("sysml"))
        (should (equal started '("/tools/sysml-lsp")))
        (eglot '(sysml-mode) project 'eglot-lsp-server '("far" 7000) '("sysml"))
        (should (equal started '("far" 7000)))
        ;; A server of another mode is not this package's to name.
        (eglot '(python-mode) project 'eglot-lsp-server '("~/bin/pylsp") '("python"))
        (should (equal started '("~/bin/pylsp")))))))

(ert-deftest sysml-eglot-finds-the-project-build ()
  (sysml-eglot-test--with-project-build root exe
    (let ((sysml-lsp-server-path nil)
          (sysml-lsp-server-args nil)
          (exec-path nil))
      (should (equal (sysml-eglot--server-command nil (cons 'transient root))
                     (list 'sysml-eglot-project-server exe :project-root root)))
      ;; Under a prefix argument the command goes to the prompt as text.
      (let ((current-prefix-arg '(4)))
        (should (equal (sysml-eglot--server-command t (cons 'transient root))
                       (list exe)))))))

(ert-deftest sysml-eglot-does-not-start-a-project-build-the-user-refused ()
  (sysml-eglot-test--with-project-build root _exe
    (let ((sysml-project-builds (list (cons root nil)))
          (sysml-lsp-server-path nil)
          (sysml-lsp-server-args nil)
          (exec-path nil))
      (should-error (sysml-eglot--server-command nil (cons 'transient root))
                    :type 'user-error)
      ;; \[eglot] is left to prompt for a server, as when there is none.
      (should (equal (sysml-eglot--server-command t (cons 'transient root))
                     '("sysml-lsp"))))))

(ert-deftest sysml-eglot-finds-the-build-in-the-buffer-project ()
  (sysml-eglot-test--with-project-build root exe
    (let ((sysml-lsp-server-path nil)
          (sysml-lsp-server-args nil)
          (exec-path nil)
          (default-directory root)
          (project-find-functions (list (lambda (dir) (cons 'transient dir)))))
      (should (equal (sysml-eglot--server-command)
                     (list 'sysml-eglot-project-server exe :project-root root))))))

(ert-deftest sysml-eglot-falls-back-to-exec-path ()
  (sysml-eglot-test--with-project-build root exe
    (let* ((empty (file-name-as-directory (make-temp-file "empty" t)))
           (sysml-lsp-server-path nil)
           (sysml-lsp-server-args nil)
           (exec-path (list (file-name-directory exe))))
      (unwind-protect
          (should (equal (sysml-eglot--server-command nil (cons 'transient empty))
                         (list exe)))
        (delete-directory empty t)))))

(ert-deftest sysml-eglot-passes-server-args ()
  (sysml-eglot-test--with-project-build root exe
    (let ((sysml-lsp-server-path nil)
          (sysml-lsp-server-args '("-strict")))
      (should (equal (sysml-eglot--server-command nil (cons 'transient root))
                     (list 'sysml-eglot-project-server exe "-strict"
                           :project-root root))))))

(ert-deftest sysml-eglot-starts-the-server-it-finds ()
  (sysml-test--require-server)
  (let* ((file (sysml-test--fixture "package P;\n"))
         (buffer (find-file-noselect file))
         (sysml-lsp-server-path sysml-test--server)
         (sysml-lsp-server-args '("-strict"))
         (exec-path nil))
    (unwind-protect
        (with-current-buffer buffer
          (apply #'eglot (eglot--guess-contact))
          (sysml-test--wait #'eglot-current-server)
          (should (equal (process-command (jsonrpc--process (eglot-current-server)))
                         (list sysml-test--server "-strict"))))
      (let ((server (with-current-buffer buffer
                      (set-buffer-modified-p nil)
                      (eglot-current-server))))
        (kill-buffer buffer)
        (when server
          (eglot-shutdown server)))
      (delete-directory (file-name-directory file) t))))

(ert-deftest sysml-eglot-passes-render-changed-on ()
  (let* (seen
         (sysml-eglot-render-changed-functions
          (list (lambda (file version) (setq seen (list file version))))))
    (eglot-handle-notification nil 'opensysml/renderChanged
                               :textDocument '(:uri "file:///tmp/m.sysml") :version 8)
    (should (equal seen '("/tmp/m.sysml" 8)))))

(ert-deftest sysml-eglot-leaves-lexical-tokens-to-the-mode ()
  (with-temp-buffer
    (sysml-mode)
    (sysml-eglot--keep-mode-faces)
    (should (local-variable-p 'eglot-semantic-token-types))
    (dolist (type '("keyword" "comment" "string" "number"))
      (should-not (member type eglot-semantic-token-types)))
    (should (member "variable" eglot-semantic-token-types))
    (dolist (modifier '("declaration" "definition" "readonly" "abstract"))
      (should-not (member modifier eglot-semantic-token-modifiers))))
  (with-temp-buffer
    (sysml-eglot--keep-mode-faces)
    (should-not (local-variable-p 'eglot-semantic-token-types))))

;;;; Running elements

(defun sysml-eglot-test--lens (line end title element kind)
  "Return a Run lens titled TITLE naming ELEMENT of KIND.
Its range is on LINE, from column 15 to column END."
  (list :range (list :start (list :line line :character 15)
                     :end (list :line line :character end))
        :command (list :title title :command "opensysml.runElement"
                       :arguments (vector (list :uri "file:///ws/m.sysml"
                                                :element element :kind kind)))))

(defmacro sysml-eglot-test--with-lenses (lenses &rest body)
  "Run BODY in a model buffer whose server answers LENSES, a vector.
`started' holds the arguments `sysml-run-element' was called with."
  (declare (indent 1))
  `(let (started)
     (cl-letf (((symbol-function 'eglot-current-server) (lambda () 'server))
               ((symbol-function 'eglot-server-capable) (lambda (&rest _) t))
               ((symbol-function 'eglot--signal-textDocument/didChange) #'ignore)
               ((symbol-function 'sysml-eglot--folders) (lambda (_) '("/ws")))
               ;; Eglot asks the server whether its project is remote.
               ((symbol-function 'eglot-uri-to-path)
                (lambda (uri) (string-remove-prefix "file://" uri)))
               ((symbol-function 'jsonrpc-request)
                (lambda (_server method _params)
                  (should (eq method :textDocument/codeLens))
                  ,lenses))
               ((symbol-function 'sysml-eglot--find-tool) (lambda (&rest _) "/bin/sysml"))
               ((symbol-function 'sysml-run-element)
                (lambda (&rest args) (setq started args))))
       (with-temp-buffer
         (insert "package Demo {\n    action def Fly;\n    action def Land;\n}\n")
         (setq buffer-file-name "/ws/m.sysml")
         (unwind-protect
             (progn ,@body)
           (setq buffer-file-name nil))))))

(defconst sysml-eglot-test--lenses
  (vector
   ;; A reference-count lens carries no command until it is resolved.
   (list :range '(:start (:line 1 :character 15) :end (:line 1 :character 18))
         :data '(:element "Demo::Fly"))
   (sysml-eglot-test--lens 1 18 "Run Fly" "Demo::Fly" "action")
   (sysml-eglot-test--lens 2 19 "Run Land" "Demo::Land" "action"))
  "The lenses of the buffer `sysml-eglot-test--with-lenses' makes.")

(ert-deftest sysml-eglot-runs-the-element-at-point ()
  (sysml-eglot-test--with-lenses sysml-eglot-test--lenses
    (goto-char (point-min))
    (search-forward "Land")
    (sysml-eglot-run-element)
    (should (equal started '("action" "Demo::Land" ("/ws") "/bin/sysml" "/ws")))))

(ert-deftest sysml-eglot-reads-the-element-away-from-a-name ()
  (sysml-eglot-test--with-lenses sysml-eglot-test--lenses
    (goto-char (point-min))
    (cl-letf (((symbol-function 'completing-read)
               (lambda (_prompt elements &rest _)
                 (should (equal elements '("Demo::Fly" "Demo::Land")))
                 "Demo::Fly")))
      (sysml-eglot-run-element))
    (should (equal started '("action" "Demo::Fly" ("/ws") "/bin/sysml" "/ws")))))

(ert-deftest sysml-eglot-reads-the-element-with-a-prefix-argument ()
  (sysml-eglot-test--with-lenses sysml-eglot-test--lenses
    (goto-char (point-min))
    (search-forward "Land")
    (cl-letf (((symbol-function 'completing-read) (lambda (&rest _) "Demo::Fly")))
      (sysml-eglot-run-element t))
    (should (equal (cadr started) "Demo::Fly"))))

(ert-deftest sysml-eglot-tells-elements-sharing-a-name-apart ()
  (sysml-eglot-test--with-lenses
      (vector (sysml-eglot-test--lens 1 18 "Run Fly" "Demo::Fly" "action")
              (sysml-eglot-test--lens 2 19 "Run Fly" "Other::Fly" "action"))
    (goto-char (point-min))
    (cl-letf (((symbol-function 'completing-read) (lambda (&rest _) "Other::Fly")))
      (sysml-eglot-run-element))
    (should (equal (cadr started) "Other::Fly"))))

(ert-deftest sysml-eglot-says-when-nothing-can-be-run ()
  (sysml-eglot-test--with-lenses (vector (aref sysml-eglot-test--lenses 0))
    (should-error (sysml-eglot-run-element) :type 'user-error)
    (should-not started)))

(ert-deftest sysml-eglot-does-not-run-without-a-server ()
  (with-temp-buffer
    (should-error (sysml-eglot-run-element) :type 'user-error)))

(defmacro sysml-eglot-test--with-server-in (dir &rest body)
  "Run BODY with DIR bound to a new directory holding `sysml-lsp' and `sysml'."
  (declare (indent 1))
  `(let ((,dir (file-name-as-directory (make-temp-file "bin" t))))
     (unwind-protect
         (progn
           (dolist (f '("sysml-lsp" "sysml"))
             (write-region "#!/bin/sh\nexec sleep 60\n" nil (expand-file-name f ,dir))
             (set-file-modes (expand-file-name f ,dir) #o755))
           ,@body)
       (delete-directory ,dir t))))

(ert-deftest sysml-eglot-finds-the-tool-beside-the-server ()
  (sysml-eglot-test--with-server-in dir
    (let ((exec-path (list dir))
          (sysml-lsp-server-path nil))
      (cl-letf (((symbol-function 'sysml-eglot--running-server) #'ignore))
        (should (equal (sysml-eglot--find-tool 'server nil)
                       (expand-file-name "sysml" dir)))))))

(ert-deftest sysml-eglot-finds-the-tool-beside-the-configured-server ()
  (sysml-eglot-test--with-server-in dir
    (let ((sysml-lsp-server-path (expand-file-name "sysml-lsp" dir))
          (exec-path nil))
      (cl-letf (((symbol-function 'sysml-eglot--running-server) #'ignore))
        (should (equal (sysml-eglot--find-tool 'server nil)
                       (expand-file-name "sysml" dir)))))))

(ert-deftest sysml-eglot-finds-the-tool-beside-the-server-that-is-running ()
  (skip-unless (not (eq system-type 'windows-nt)))
  ;; The server entered at the prompt of C-u M-x eglot is one no setting names.
  (sysml-eglot-test--with-server-in dir
    (let* ((sysml-lsp-server-path "/nonexistent/sysml-lsp")
           (exec-path nil)
           (process (make-process :name "sysml-lsp" :noquery t
                                  :command (list (expand-file-name "sysml-lsp" dir)))))
      (unwind-protect
          (cl-letf (((symbol-function 'jsonrpc--process) (lambda (_) process)))
            (should (equal (sysml-eglot--find-tool 'server nil)
                           (expand-file-name "sysml" dir))))
        (delete-process process)))))

(ert-deftest sysml-eglot-finds-the-tool-beside-a-server-named-from-the-project-root ()
  (skip-unless (not (eq system-type 'windows-nt)))
  ;; Eglot starts the server in the project root, so a relative name entered
  ;; at its prompt is not one to resolve against the buffer's directory.
  (sysml-eglot-test--with-server-in root
    (sysml-eglot-test--with-server-in nested
      (let* ((sysml-lsp-server-path nil)
             (exec-path nil)
             (process (let ((default-directory root))
                        (make-process :name "sysml-lsp" :noquery t
                                      :command '("./sysml-lsp"))))
             (default-directory nested))
        (unwind-protect
            (cl-letf (((symbol-function 'jsonrpc--process) (lambda (_) process)))
              (should (equal (sysml-eglot--find-tool 'server (list root))
                             (expand-file-name "sysml" root))))
          (delete-process process))))))

;;;; Live server

(defmacro sysml-eglot-test--with-session (file &rest body)
  "Visit FILE under a live `sysml-lsp' Eglot session and run BODY in its buffer."
  (declare (indent 1))
  `(progn
     (sysml-test--require-server)
     (let* ((file ,file)
            (buffer (find-file-noselect file)))
       (unwind-protect
           (with-current-buffer buffer
             (eglot '(sysml-mode kerml-mode) `(transient . ,default-directory) 'eglot-lsp-server
                    (list sysml-test--server) '("sysml" "kerml"))
             (sysml-test--wait #'eglot-current-server)
             ,@body)
         ;; Close the document while the server still runs, then stop it, so
         ;; the next test does not join a server that is shutting down.
         (let ((server (with-current-buffer buffer
                         (set-buffer-modified-p nil)
                         (eglot-current-server))))
           (kill-buffer buffer)
           (when server
             (eglot-shutdown server)))
         (delete-directory (file-name-directory file) t)))))

(defun sysml-eglot-test--definition ()
  "Return the locations the server gives for the definition of the name at point."
  (jsonrpc-request (eglot-current-server) :textDocument/definition
                   (list :textDocument (list :uri (eglot-path-to-uri buffer-file-name))
                         :position (list :line (1- (line-number-at-pos))
                                         :character (current-column)))))

(ert-deftest sysml-eglot-starts-a-configured-server-in-a-refused-project ()
  ;; Naming the server is the user's own decision, whatever was answered
  ;; about what the project builds.
  (sysml-eglot-test--with-project-build root exe
    (write-region "" nil (expand-file-name "bin/sysml" root))
    (set-file-modes (expand-file-name "bin/sysml" root) #o755)
    (dolist (sysml-project-builds (list nil (list (cons root nil))))
      (let ((sysml-lsp-server-path exe)
            (exec-path nil)
            (noninteractive t))
        (cl-letf (((symbol-function 'y-or-n-p)
                   (lambda (&rest _) (ert-fail "asked about the project build"))))
          (ert-with-message-capture said
            (should (equal (sysml-eglot--server-command nil (cons 'transient root))
                           (list exe)))
            (should (equal (sysml-find-tool (sysml--find-server root) root)
                           (expand-file-name "bin/sysml" root)))
            (should (equal said ""))))))))

(ert-deftest sysml-eglot-live-starts-a-configured-server-in-a-refused-project ()
  (sysml-test--require-server)
  (let* ((root (file-name-as-directory (make-temp-file "proj" t)))
         (exe (expand-file-name "bin/sysml-lsp" root))
         (file (expand-file-name "m.sysml" root))
         (project `(transient . ,root))
         (sysml-lsp-server-path exe)
         (exec-path nil)
         (sysml-project-builds (list (cons root nil)))
         (noninteractive t)
         (buffer nil))
    (unwind-protect
        (cl-letf (((symbol-function 'y-or-n-p)
                   (lambda (&rest _) (ert-fail "asked about the project build"))))
          (make-directory (file-name-directory exe))
          (copy-file sysml-test--server exe)
          (write-region "package P;\n" nil file)
          (setq buffer (find-file-noselect file))
          (with-current-buffer buffer
            (let ((contact (sysml-eglot--server-command nil project)))
              (eglot '(sysml-mode kerml-mode) project 'eglot-lsp-server contact
                     '("sysml" "kerml")))
            (sysml-test--wait #'eglot-current-server)
            (let ((server (eglot-current-server)))
              (should (equal (car (process-command (jsonrpc--process server))) exe))
              (eglot-reconnect server)
              (sysml-test--wait #'eglot-current-server)
              (should (equal (car (process-command
                                   (jsonrpc--process (eglot-current-server))))
                             exe)))))
      (when buffer
        (let ((server (with-current-buffer buffer
                        (set-buffer-modified-p nil)
                        (eglot-current-server))))
          (kill-buffer buffer)
          (when server (ignore-errors (eglot-shutdown server)))))
      (delete-directory root t))))

(ert-deftest sysml-eglot-live-does-not-restart-a-build-no-longer-allowed ()
  (sysml-test--require-server)
  (let* ((root (file-name-as-directory (make-temp-file "proj" t)))
         (exe (expand-file-name "bin/sysml-lsp" root))
         (file (expand-file-name "m.sysml" root))
         (project `(transient . ,root))
         (sysml-lsp-server-path nil)
         (exec-path nil)
         (sysml-project-builds (list (cons root t)))
         (buffer nil)
         (started nil))
    (unwind-protect
        (progn
          (make-directory (file-name-directory exe))
          (copy-file sysml-test--server exe)
          (write-region "package P;\n" nil file)
          (setq buffer (find-file-noselect file))
          (with-current-buffer buffer
            (let ((contact (sysml-eglot--server-command nil project)))
              (eglot '(sysml-mode kerml-mode) project (car contact) (cdr contact)
                     '("sysml" "kerml")))
            (sysml-test--wait #'eglot-current-server)
            (let ((server (eglot-current-server)))
              (should (equal (car (process-command (jsonrpc--process server))) exe))
              ;; The user takes the answer back; the build may have changed since.
              (setq sysml-project-builds (list (cons root nil)))
              (cl-letf (((symbol-function 'make-process)
                         (lambda (&rest args) (push args started) (error "Started"))))
                (let ((message (cadr (should-error (eglot-reconnect server)
                                                   :type 'user-error))))
                  (should (string-search "sysml-project-builds" message))))
              (should-not started))))
      (when buffer
        (let ((server (with-current-buffer buffer
                        (set-buffer-modified-p nil)
                        (eglot-current-server))))
          (kill-buffer buffer)
          (when server (ignore-errors (eglot-shutdown server)))))
      (delete-directory root t))))

(ert-deftest sysml-eglot-live-advertises-rendering ()
  (sysml-eglot-test--with-session (sysml-test--fixture "part def A;\n")
    (should (eglot-server-capable :experimental :openSysmlRender))))

(ert-deftest sysml-eglot-live-publishes-diagnostics ()
  (sysml-eglot-test--with-session (sysml-test--fixture "part def A {\n")
    ;; Flymake starts after a command, and a batch Emacs runs none.
    (flymake-start)
    (sysml-test--wait #'flymake-diagnostics)))

(defun sysml-eglot-test--severities ()
  "Return the LSP severity of each diagnostic the server last published here."
  (flymake-start)
  (mapcar (lambda (diagnostic)
            (plist-get (alist-get 'eglot-lsp-diag (flymake-diagnostic-data diagnostic))
                       :severity))
          (flymake-diagnostics)))

(ert-deftest sysml-eglot-live-takes-strict-conformance-from-the-workspace-configuration ()
  (let ((configuration (default-value 'eglot-workspace-configuration)))
    (unwind-protect
        (progn
          (setq-default eglot-workspace-configuration '(:sysml (:strictConformance t)))
          (sysml-eglot-test--with-session
              (sysml-test--fixture "package P {\n    part def A;\n    part def A;\n}\n")
            ;; Two duplicate names: errors (1) when strict, warnings (2) otherwise.
            (sysml-test--wait (lambda () (equal (sysml-eglot-test--severities) '(1 1))))
            ;; A changed value reaches a running server without a restart.
            (setq-default eglot-workspace-configuration
                          '(:sysml (:strictConformance :json-false)))
            (eglot-signal-didChangeConfiguration (eglot-current-server))
            (sysml-test--wait (lambda () (equal (sysml-eglot-test--severities) '(2 2))))))
      (setq-default eglot-workspace-configuration configuration))))

(ert-deftest sysml-eglot-live-goes-to-definition ()
  (sysml-eglot-test--with-session
      (sysml-test--fixture "package P {\n    part def Engine;\n    part e : Engine;\n}\n")
    (goto-char (point-min))
    (search-forward ": Engine")
    (backward-char 2)
    (let ((location (xref-item-location
                     (car (xref-backend-definitions 'eglot (xref-backend-identifier-at-point 'eglot))))))
      (should (= (xref-location-line location) 2)))))

(ert-deftest sysml-eglot-live-shows-a-library-declaration ()
  (sysml-eglot-test--with-session
      (sysml-test--fixture "package P {\n    private import ScalarValues::*;\n    attribute x : Integer;\n}\n")
    (goto-char (point-min))
    (search-forward ": Integer")
    (backward-char 2)
    (let* ((location (aref (sysml-eglot-test--definition) 0))
           (uri (plist-get location :uri))
           (buffer (progn
                     (should (sysml-library-uri-p uri))
                     (sysml-eglot-stdlib-buffer uri))))
      (unwind-protect
          (with-current-buffer buffer
            (should buffer-read-only)
            (should (derived-mode-p 'kerml-mode))
            (goto-char (car (eglot-range-region (plist-get location :range))))
            (should (string-match-p "datatype Integer"
                                    (buffer-substring (line-beginning-position) (line-end-position)))))
        (kill-buffer buffer)))))

(ert-deftest sysml-eglot-live-goes-to-a-library-definition ()
  (sysml-eglot-test--with-session
      (sysml-test--fixture "package P {\n    private import ScalarValues::*;\n    attribute x : Integer;\n}\n")
    (goto-char (point-min))
    (search-forward ": Integer")
    (backward-char 2)
    (let* ((item (car (xref-backend-definitions 'eglot (xref-backend-identifier-at-point 'eglot))))
           (marker (xref-location-marker (xref-item-location item)))
           (buffer (marker-buffer marker)))
      (unwind-protect
          (with-current-buffer buffer
            (should (sysml-library-uri-p sysml-library-uri))
            (should-not buffer-file-name)
            (should buffer-read-only)
            ;; Only an item with a match length is offered for replacement.
            (should-not (xref-match-length item))
            (should (string-match-p "datatype Integer" (xref-item-summary item)))
            (goto-char marker)
            (should (string-match-p "datatype Integer"
                                    (buffer-substring (line-beginning-position) (line-end-position)))))
        (kill-buffer buffer)))))

(ert-deftest sysml-eglot-live-formats-with-the-mode-offset ()
  (sysml-eglot-test--with-session (sysml-test--fixture "package P {\npart def A;\n}\n")
    (setq-local sysml-indent-offset 3)
    (eglot-format-buffer)
    (should (equal (buffer-string) "package P {\n   part def A;\n}\n"))))

(ert-deftest sysml-eglot-live-reports-each-change ()
  (let* (versions
         (sysml-eglot-render-changed-functions
          (list (lambda (_file version) (push version versions)))))
    (sysml-eglot-test--with-session (sysml-test--fixture "package P {\n    part def A;\n}\n")
      (sysml-test--wait (lambda () versions))
      (let ((opened (car versions)))
        (goto-char (point-max))
        (insert "part def B;\n")
        (sysml-test--wait (lambda () (> (car versions) opened)))))))

(ert-deftest sysml-eglot-live-semantic-tokens-keep-keyword-faces ()
  (sysml-eglot-test--with-session
      (sysml-test--fixture "package P {\n    part def Engine;\n    part e : Engine;\n}\n")
    (should eglot-semantic-tokens-mode)
    (goto-char (point-min))
    (search-forward "part e")
    (let ((keyword (match-beginning 0))
          (name (1- (point))))
      ;; The server's token for `e' shows its answer has been drawn.
      (sysml-test--wait (lambda ()
                          (font-lock-ensure)
                          (get-text-property name 'face)))
      (should (eq (get-text-property keyword 'face) 'sysml-declaration-keyword-face)))))

(ert-deftest sysml-eglot-live-runs-the-element-at-point ()
  (let ((sysml (expand-file-name "bin/sysml" sysml-test--repo)))
    (unless (file-executable-p sysml)
      (sysml-test--require-server)
      (ert-skip (format "%s is missing; run `make build'" sysml)))
    (sysml-eglot-test--with-session
        (sysml-test--fixture "package Demo {\n    action def Fly;\n    part def Wing;\n}\n")
      (let ((exec-path (cons (file-name-directory sysml) exec-path))
            (root (file-name-directory buffer-file-name))
            started)
        (cl-letf (((symbol-function 'compilation-start)
                   (lambda (command &rest _) (setq started (list command default-directory)))))
          ;; An edit not yet sent: the lens must still be found where the name now is.
          (goto-char (point-min))
          (insert "\n")
          (search-forward "Fly")
          (cl-letf (((symbol-function 'save-some-buffers) (lambda (&rest _) (save-buffer))))
            (sysml-eglot-run-element)))
        (should (equal (car started)
                       (mapconcat #'shell-quote-argument
                                  (list sysml "-action" "Demo::Fly" (directory-file-name root))
                                  " ")))
        (should (equal (cadr started) root))))))

(provide 'sysml-eglot-test)

;;; sysml-eglot-test.el ends here
