"""Diagnostic class wrapping protobuf diagnostic message."""

from opensysml.proto import sysml_pb2


class DiagnosticEdit:
    """A source replacement in a diagnostic quick fix."""

    def __init__(self, wire: sysml_pb2.DiagnosticEdit):
        self._pb = wire

    @property
    def span(self) -> sysml_pb2.Span | None:
        """The range to replace, or None if the service supplied no range."""
        return self._pb.span if self._pb.HasField("span") else None

    @property
    def new_text(self) -> str:
        """The replacement text."""
        return self._pb.new_text


class DiagnosticFix:
    """One suggested way to resolve a diagnostic."""

    def __init__(self, wire: sysml_pb2.DiagnosticFix):
        self._pb = wire

    @property
    def title(self) -> str:
        """The human-readable description of the fix."""
        return self._pb.title

    @property
    def preferred(self) -> bool:
        """Whether the service recommends this fix."""
        return self._pb.preferred

    @property
    def edits(self) -> list[DiagnosticEdit]:
        """The edits to apply together."""
        return [DiagnosticEdit(edit) for edit in self._pb.edits]


class Diagnostic:
    """Represents a parse diagnostic (error or warning).
    
    Attributes:
        severity (str): Diagnostic severity (e.g., "error", "warning")
        message (str): Diagnostic message
        code (str): Stable identifier of what was found (a validation code,
            "syntax", "choice-point", "guard-unevaluable"); "" when none
        order_dependent (list[str]): On a "choice-point", the features the
            conflicting alternatives wrote, whose values the run holds only up
            to the order it took; empty otherwise
        independent (bool): On a "choice-point", whether the alternatives
            commute, so the run's values stand whichever was taken
        fixes (list[DiagnosticFix]): Suggested source edits, if any
        file (str): Source file name
        start_line (int): Starting line number (1-based)
        start_column (int): Starting column number (1-based)
        end_line (int): Ending line number (1-based)
        end_column (int): Ending column number (1-based)
        span: Protobuf Span object
    """
    
    def __init__(self, pb_diagnostic):
        """Initialize Diagnostic from protobuf Diagnostic message.
        
        Args:
            pb_diagnostic: sysml_pb2.Diagnostic protobuf message
        """
        self._pb = pb_diagnostic
    
    @property
    def severity(self):
        """Get diagnostic severity."""
        return self._pb.severity
    
    @property
    def message(self):
        """Get diagnostic message."""
        return self._pb.message
    
    @property
    def code(self):
        """Get the diagnostic code, independent of the message wording."""
        return self._pb.code
    
    @property
    def order_dependent(self):
        """The features a choice point left order-dependent; empty otherwise."""
        return list(self._pb.order_dependent)

    @property
    def independent(self):
        """Whether a choice point's alternatives commute."""
        return self._pb.independent

    @property
    def fixes(self) -> list[DiagnosticFix]:
        """Suggested source edits; empty when the service supplied none."""
        return [DiagnosticFix(fix) for fix in self._pb.fixes]

    @property
    def span(self):
        """Get protobuf Span object."""
        return self._pb.span
    
    @property
    def file(self):
        """Get source file name."""
        return self._pb.span.file
    
    @property
    def start_line(self):
        """Get starting line number (1-based)."""
        return self._pb.span.start_line
    
    @property
    def start_column(self):
        """Get starting column number (1-based)."""
        return self._pb.span.start_col
    
    @property
    def end_line(self):
        """Get ending line number (1-based)."""
        return self._pb.span.end_line
    
    @property
    def end_column(self):
        """Get ending column number (1-based)."""
        return self._pb.span.end_col
    
    def __str__(self):
        """String representation: 'file:line:col: severity: message'."""
        return (
            f"{self.file}:{self.start_line}:{self.start_column}: "
            f"{self.severity}: {self.message}"
        )
    
    def __repr__(self):
        """Detailed representation."""
        return (
            f"Diagnostic(severity={self.severity!r}, "
            f"message={self.message!r}, "
            f"code={self.code!r}, "
            f"file={self.file!r}, "
            f"line={self.start_line})"
        )
