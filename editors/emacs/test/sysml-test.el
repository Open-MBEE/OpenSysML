;;; sysml-test.el --- Helpers the OpenSysML Emacs suites share  -*- lexical-binding: t; -*-

;; Copyright The OpenSysML Authors
;; SPDX-License-Identifier: Apache-2.0

;;; Commentary:

;; The live tests need `bin/sysml-lsp' (run `make build'); they skip
;; without it, and fail instead when OPENSYSML_REQUIRE_EMACS_LSP is set, as
;; CI sets it.  `sysml-test--with-session' starts the server under the
;; client deps.el installed, through that client's own test file.

;;; Code:

(require 'ert)
(require 'ert-x)

(defvar sysml-test-client)

(defconst sysml-test--repo
  (expand-file-name "../../../" (file-name-directory (or load-file-name buffer-file-name)))
  "Root of the OpenSysML checkout.")

(defconst sysml-test--server
  (expand-file-name "bin/sysml-lsp" sysml-test--repo)
  "The server `make build' writes.")

(defun sysml-test--require-server ()
  "Skip the test unless the built server exists, or fail when it is required."
  (unless (file-executable-p sysml-test--server)
    (if (getenv "OPENSYSML_REQUIRE_EMACS_LSP")
        (ert-fail (format "%s is missing; run `make build'" sysml-test--server))
      (ert-skip (format "%s is missing; run `make build'" sysml-test--server)))))

(defun sysml-test--wait (pred &optional seconds)
  "Process input until PRED holds, failing after SECONDS (default 20).
Idle timers run too, as they do while a user waits: Eglot sends a
buffer's changes from one."
  (let ((deadline (+ (float-time) (or seconds 20))))
    (while (not (funcall pred))
      (when (> (float-time) deadline)
        (ert-fail "timed out waiting for the language server"))
      (accept-process-output nil 0.1)
      (ert-run-idle-timers))))

(defun sysml-test--fixture (text)
  "Write TEXT to a .sysml file in a fresh directory and return its name.
Each test gets its own directory, so its own workspace."
  (let ((file (expand-file-name "model.sysml" (make-temp-file "sysml-lsp-test" t))))
    (write-region text nil file)
    file))

;;;; Another host

(defvar tramp-methods)
(defvar tramp-default-host-alist)
(defvar tramp-remote-path)
(declare-function tramp-cleanup-all-connections "tramp-cmds")

(defmacro sysml-test--with-remote-host (root path &rest body)
  "Run BODY with ROOT bound to a fresh directory on a host reached over TRAMP.
The host is this machine through a local shell, so its files can be
written under their local names.  PATH is bound to the local name of a
fresh directory on that host's `exec-path', which this Emacs's own
`exec-path' does not hold."
  (declare (indent 2))
  `(progn
     (skip-unless (not (eq system-type 'windows-nt)))
     (require 'tramp)
     (add-to-list 'tramp-methods
                  '("sysmlmock"
                    (tramp-login-program "sh")
                    (tramp-login-args (("-i")))
                    (tramp-remote-shell "/bin/sh")
                    (tramp-remote-shell-args ("-c"))
                    (tramp-connection-timeout 10)))
     ;; A connection an earlier test left would keep its own `exec-path'.
     (tramp-cleanup-all-connections)
     (let* ((,path (file-name-as-directory (make-temp-file "path" t)))
            (tramp-default-host-alist `(("\\`sysmlmock\\'" nil ,(system-name))))
            (tramp-remote-path (list ,path 'tramp-default-remote-path))
            (,root (file-name-as-directory
                    (make-temp-file (concat "/sysmlmock::" temporary-file-directory "proj")
                                    t))))
       (unwind-protect
           (progn ,@body)
         (delete-directory ,root t)
         (delete-directory ,path t)
         (tramp-cleanup-all-connections)))))

(defun sysml-test--executable (file &optional script)
  "Write FILE as an executable holding the shell SCRIPT, or nothing."
  (make-directory (file-name-directory file) t)
  (write-region (or script "") nil file)
  (set-file-modes file #o755))

(defmacro sysml-test--with-session (file &rest body)
  "Visit FILE under a live `sysml-lsp' session and run BODY in its buffer.
The session is the client's the suites run under, `sysml-test-client'."
  (declare (indent 1))
  (pcase sysml-test-client
    ('eglot `(sysml-eglot-test--with-session ,file ,@body))
    ('lsp-mode `(sysml-lsp-test--with-session ,file ,@body))))

(provide 'sysml-test)

;;; sysml-test.el ends here
