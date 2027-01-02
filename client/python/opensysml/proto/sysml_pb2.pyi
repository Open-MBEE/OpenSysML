from google.protobuf.internal import containers as _containers
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Iterable as _Iterable, Mapping as _Mapping
from typing import ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class FailureReason(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    FAILURE_REASON_UNSPECIFIED: _ClassVar[FailureReason]
    FAILURE_REASON_EVALUATION: _ClassVar[FailureReason]
    FAILURE_REASON_WRONG_KIND: _ClassVar[FailureReason]
    FAILURE_REASON_AMBIGUOUS_SUBJECT: _ClassVar[FailureReason]
    FAILURE_REASON_UNDECIDED: _ClassVar[FailureReason]

class StabilityStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    STABILITY_STATUS_UNSPECIFIED: _ClassVar[StabilityStatus]
    STABILITY_STATUS_STABLE: _ClassVar[StabilityStatus]
    STABILITY_STATUS_EXPERIMENTAL: _ClassVar[StabilityStatus]

class LookupKind(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    LOOKUP_KIND_UNSPECIFIED: _ClassVar[LookupKind]
    LOOKUP_KIND_QUALIFIED_NAME: _ClassVar[LookupKind]
    LOOKUP_KIND_ELEMENT_ID: _ClassVar[LookupKind]

class EditFailure(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    EDIT_FAILURE_UNSPECIFIED: _ClassVar[EditFailure]
    EDIT_FAILURE_NO_OPERATIONS: _ClassVar[EditFailure]
    EDIT_FAILURE_UNKNOWN_TARGET: _ClassVar[EditFailure]
    EDIT_FAILURE_AMBIGUOUS_TARGET: _ClassVar[EditFailure]
    EDIT_FAILURE_NOT_VALUED: _ClassVar[EditFailure]
    EDIT_FAILURE_INVALID_VALUE: _ClassVar[EditFailure]
    EDIT_FAILURE_INVALID_NAME: _ClassVar[EditFailure]
    EDIT_FAILURE_NOT_NAMED: _ClassVar[EditFailure]
    EDIT_FAILURE_RENAME_REFERENCED: _ClassVar[EditFailure]
    EDIT_FAILURE_OVERLAPPING_EDITS: _ClassVar[EditFailure]
    EDIT_FAILURE_RESULT_INVALID: _ClassVar[EditFailure]
    EDIT_FAILURE_OWNER_UNKNOWN: _ClassVar[EditFailure]
    EDIT_FAILURE_OWNER_NOT_NAMESPACE: _ClassVar[EditFailure]
    EDIT_FAILURE_ILLEGAL_KIND: _ClassVar[EditFailure]
    EDIT_FAILURE_MEMBER_NAME_TAKEN: _ClassVar[EditFailure]
    EDIT_FAILURE_DELETE_REFERENCED: _ClassVar[EditFailure]
    EDIT_FAILURE_OWNER_INSIDE_TARGET: _ClassVar[EditFailure]
    EDIT_FAILURE_MOVE_REFERENCED: _ClassVar[EditFailure]
    EDIT_FAILURE_REFERENCED_ELSEWHERE: _ClassVar[EditFailure]

class PrimitiveOperator(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    PRIMITIVE_OPERATOR_UNSPECIFIED: _ClassVar[PrimitiveOperator]
    PRIMITIVE_OPERATOR_EQUAL: _ClassVar[PrimitiveOperator]
    PRIMITIVE_OPERATOR_GREATER: _ClassVar[PrimitiveOperator]
    PRIMITIVE_OPERATOR_LESS: _ClassVar[PrimitiveOperator]
    PRIMITIVE_OPERATOR_LESS_EQUAL: _ClassVar[PrimitiveOperator]
    PRIMITIVE_OPERATOR_GREATER_EQUAL: _ClassVar[PrimitiveOperator]
    PRIMITIVE_OPERATOR_IN: _ClassVar[PrimitiveOperator]
    PRIMITIVE_OPERATOR_INSTANCE_OF: _ClassVar[PrimitiveOperator]

class CompositeOperator(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    COMPOSITE_OPERATOR_UNSPECIFIED: _ClassVar[CompositeOperator]
    COMPOSITE_OPERATOR_AND: _ClassVar[CompositeOperator]
    COMPOSITE_OPERATOR_OR: _ClassVar[CompositeOperator]
FAILURE_REASON_UNSPECIFIED: FailureReason
FAILURE_REASON_EVALUATION: FailureReason
FAILURE_REASON_WRONG_KIND: FailureReason
FAILURE_REASON_AMBIGUOUS_SUBJECT: FailureReason
FAILURE_REASON_UNDECIDED: FailureReason
STABILITY_STATUS_UNSPECIFIED: StabilityStatus
STABILITY_STATUS_STABLE: StabilityStatus
STABILITY_STATUS_EXPERIMENTAL: StabilityStatus
LOOKUP_KIND_UNSPECIFIED: LookupKind
LOOKUP_KIND_QUALIFIED_NAME: LookupKind
LOOKUP_KIND_ELEMENT_ID: LookupKind
EDIT_FAILURE_UNSPECIFIED: EditFailure
EDIT_FAILURE_NO_OPERATIONS: EditFailure
EDIT_FAILURE_UNKNOWN_TARGET: EditFailure
EDIT_FAILURE_AMBIGUOUS_TARGET: EditFailure
EDIT_FAILURE_NOT_VALUED: EditFailure
EDIT_FAILURE_INVALID_VALUE: EditFailure
EDIT_FAILURE_INVALID_NAME: EditFailure
EDIT_FAILURE_NOT_NAMED: EditFailure
EDIT_FAILURE_RENAME_REFERENCED: EditFailure
EDIT_FAILURE_OVERLAPPING_EDITS: EditFailure
EDIT_FAILURE_RESULT_INVALID: EditFailure
EDIT_FAILURE_OWNER_UNKNOWN: EditFailure
EDIT_FAILURE_OWNER_NOT_NAMESPACE: EditFailure
EDIT_FAILURE_ILLEGAL_KIND: EditFailure
EDIT_FAILURE_MEMBER_NAME_TAKEN: EditFailure
EDIT_FAILURE_DELETE_REFERENCED: EditFailure
EDIT_FAILURE_OWNER_INSIDE_TARGET: EditFailure
EDIT_FAILURE_MOVE_REFERENCED: EditFailure
EDIT_FAILURE_REFERENCED_ELSEWHERE: EditFailure
PRIMITIVE_OPERATOR_UNSPECIFIED: PrimitiveOperator
PRIMITIVE_OPERATOR_EQUAL: PrimitiveOperator
PRIMITIVE_OPERATOR_GREATER: PrimitiveOperator
PRIMITIVE_OPERATOR_LESS: PrimitiveOperator
PRIMITIVE_OPERATOR_LESS_EQUAL: PrimitiveOperator
PRIMITIVE_OPERATOR_GREATER_EQUAL: PrimitiveOperator
PRIMITIVE_OPERATOR_IN: PrimitiveOperator
PRIMITIVE_OPERATOR_INSTANCE_OF: PrimitiveOperator
COMPOSITE_OPERATOR_UNSPECIFIED: CompositeOperator
COMPOSITE_OPERATOR_AND: CompositeOperator
COMPOSITE_OPERATOR_OR: CompositeOperator

class Verdict(_message.Message):
    __slots__ = ("kind", "element_id", "element", "holds", "condition", "instance_id", "instance_type_id", "error", "failure_reason", "requirement_id", "engine", "strength", "bounds", "instance_path", "question", "status", "witness", "notes")
    KIND_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    HOLDS_FIELD_NUMBER: _ClassVar[int]
    CONDITION_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENT_ID_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_PATH_FIELD_NUMBER: _ClassVar[int]
    QUESTION_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    WITNESS_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    kind: str
    element_id: str
    element: str
    holds: bool
    condition: str
    instance_id: int
    instance_type_id: str
    error: str
    failure_reason: FailureReason
    requirement_id: str
    engine: str
    strength: str
    bounds: _containers.RepeatedCompositeFieldContainer[Bound]
    instance_path: str
    question: str
    status: str
    witness: _containers.RepeatedCompositeFieldContainer[WitnessAssignment]
    notes: _containers.RepeatedCompositeFieldContainer[VerdictNote]
    def __init__(self, kind: _Optional[str] = ..., element_id: _Optional[str] = ..., element: _Optional[str] = ..., holds: _Optional[bool] = ..., condition: _Optional[str] = ..., instance_id: _Optional[int] = ..., instance_type_id: _Optional[str] = ..., error: _Optional[str] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., requirement_id: _Optional[str] = ..., engine: _Optional[str] = ..., strength: _Optional[str] = ..., bounds: _Optional[_Iterable[_Union[Bound, _Mapping]]] = ..., instance_path: _Optional[str] = ..., question: _Optional[str] = ..., status: _Optional[str] = ..., witness: _Optional[_Iterable[_Union[WitnessAssignment, _Mapping]]] = ..., notes: _Optional[_Iterable[_Union[VerdictNote, _Mapping]]] = ...) -> None: ...

class VerdictNote(_message.Message):
    __slots__ = ("kind", "subject", "text")
    KIND_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    kind: str
    subject: str
    text: str
    def __init__(self, kind: _Optional[str] = ..., subject: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class WitnessAssignment(_message.Message):
    __slots__ = ("feature", "value", "unit", "exact")
    FEATURE_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    EXACT_FIELD_NUMBER: _ClassVar[int]
    feature: str
    value: Value
    unit: str
    exact: str
    def __init__(self, feature: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ..., unit: _Optional[str] = ..., exact: _Optional[str] = ...) -> None: ...

class Bound(_message.Message):
    __slots__ = ("name", "limit", "reached")
    NAME_FIELD_NUMBER: _ClassVar[int]
    LIMIT_FIELD_NUMBER: _ClassVar[int]
    REACHED_FIELD_NUMBER: _ClassVar[int]
    name: str
    limit: int
    reached: bool
    def __init__(self, name: _Optional[str] = ..., limit: _Optional[int] = ..., reached: _Optional[bool] = ...) -> None: ...

class VerifyConstraintRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id", "subject_symbol_id", "engine", "question", "arguments", "named_arguments")
    class NamedArgumentsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    QUESTION_FIELD_NUMBER: _ClassVar[int]
    ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    NAMED_ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    subject_symbol_id: str
    engine: str
    question: str
    arguments: _containers.RepeatedCompositeFieldContainer[Value]
    named_arguments: _containers.MessageMap[str, Value]
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ..., subject_symbol_id: _Optional[str] = ..., engine: _Optional[str] = ..., question: _Optional[str] = ..., arguments: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., named_arguments: _Optional[_Mapping[str, Value]] = ...) -> None: ...

class VerifyConstraintResponse(_message.Message):
    __slots__ = ("verdict", "instances", "error", "diagnostics")
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    verdict: Verdict
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, verdict: _Optional[_Union[Verdict, _Mapping]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class VerifyRequirementRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id", "subject_symbol_id", "engine", "question", "arguments", "named_arguments")
    class NamedArgumentsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    QUESTION_FIELD_NUMBER: _ClassVar[int]
    ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    NAMED_ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    subject_symbol_id: str
    engine: str
    question: str
    arguments: _containers.RepeatedCompositeFieldContainer[Value]
    named_arguments: _containers.MessageMap[str, Value]
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ..., subject_symbol_id: _Optional[str] = ..., engine: _Optional[str] = ..., question: _Optional[str] = ..., arguments: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., named_arguments: _Optional[_Mapping[str, Value]] = ...) -> None: ...

class VerificationVerdict(_message.Message):
    __slots__ = ("case_id", "kind", "detail", "subcase", "requirement_id", "instance_id", "instance_type_id")
    CASE_ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    SUBCASE_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENT_ID_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    case_id: str
    kind: str
    detail: str
    subcase: bool
    requirement_id: str
    instance_id: int
    instance_type_id: str
    def __init__(self, case_id: _Optional[str] = ..., kind: _Optional[str] = ..., detail: _Optional[str] = ..., subcase: _Optional[bool] = ..., requirement_id: _Optional[str] = ..., instance_id: _Optional[int] = ..., instance_type_id: _Optional[str] = ...) -> None: ...

class VerifyRequirementResponse(_message.Message):
    __slots__ = ("verdict", "instances", "error", "diagnostics", "verification_verdicts")
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_VERDICTS_FIELD_NUMBER: _ClassVar[int]
    verdict: Verdict
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    verification_verdicts: _containers.RepeatedCompositeFieldContainer[VerificationVerdict]
    def __init__(self, verdict: _Optional[_Union[Verdict, _Mapping]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., verification_verdicts: _Optional[_Iterable[_Union[VerificationVerdict, _Mapping]]] = ...) -> None: ...

class VerifySatisfactionRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id", "engine", "question")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    QUESTION_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    engine: str
    question: str
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ..., engine: _Optional[str] = ..., question: _Optional[str] = ...) -> None: ...

class VerifySatisfactionResponse(_message.Message):
    __slots__ = ("verdicts", "instances", "error", "diagnostics", "failure_reason", "verification_verdicts")
    VERDICTS_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_VERDICTS_FIELD_NUMBER: _ClassVar[int]
    verdicts: _containers.RepeatedCompositeFieldContainer[Verdict]
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    failure_reason: FailureReason
    verification_verdicts: _containers.RepeatedCompositeFieldContainer[VerificationVerdict]
    def __init__(self, verdicts: _Optional[_Iterable[_Union[Verdict, _Mapping]]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., verification_verdicts: _Optional[_Iterable[_Union[VerificationVerdict, _Mapping]]] = ...) -> None: ...

class ValidateInstanceRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id", "engine")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    engine: str
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ..., engine: _Optional[str] = ...) -> None: ...

class ValidateInstanceResponse(_message.Message):
    __slots__ = ("verdicts", "summary", "instances", "error", "diagnostics", "failure_reason", "verification_verdicts", "bounded")
    VERDICTS_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_VERDICTS_FIELD_NUMBER: _ClassVar[int]
    BOUNDED_FIELD_NUMBER: _ClassVar[int]
    verdicts: _containers.RepeatedCompositeFieldContainer[Verdict]
    summary: Verdict
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    failure_reason: FailureReason
    verification_verdicts: _containers.RepeatedCompositeFieldContainer[VerificationVerdict]
    bounded: bool
    def __init__(self, verdicts: _Optional[_Iterable[_Union[Verdict, _Mapping]]] = ..., summary: _Optional[_Union[Verdict, _Mapping]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., verification_verdicts: _Optional[_Iterable[_Union[VerificationVerdict, _Mapping]]] = ..., bounded: _Optional[bool] = ...) -> None: ...

class EvaluateCalcRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id", "arguments", "engine", "unit_system")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    UNIT_SYSTEM_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    arguments: _containers.RepeatedCompositeFieldContainer[Value]
    engine: str
    unit_system: str
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ..., arguments: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., engine: _Optional[str] = ..., unit_system: _Optional[str] = ...) -> None: ...

class EvaluateCalcResponse(_message.Message):
    __slots__ = ("result", "outputs", "error", "diagnostics", "failure_reason", "engine", "strength", "bounds", "unit_system")
    RESULT_FIELD_NUMBER: _ClassVar[int]
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    UNIT_SYSTEM_FIELD_NUMBER: _ClassVar[int]
    result: Value
    outputs: _containers.RepeatedCompositeFieldContainer[CalcOutput]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    failure_reason: FailureReason
    engine: str
    strength: str
    bounds: _containers.RepeatedCompositeFieldContainer[Bound]
    unit_system: str
    def __init__(self, result: _Optional[_Union[Value, _Mapping]] = ..., outputs: _Optional[_Iterable[_Union[CalcOutput, _Mapping]]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., engine: _Optional[str] = ..., strength: _Optional[str] = ..., bounds: _Optional[_Iterable[_Union[Bound, _Mapping]]] = ..., unit_system: _Optional[str] = ...) -> None: ...

class CalcOutput(_message.Message):
    __slots__ = ("name", "value")
    NAME_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    name: str
    value: Value
    def __init__(self, name: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...

class CaseEvaluation(_message.Message):
    __slots__ = ("function_id", "arguments", "result", "error", "selected", "tied")
    FUNCTION_ID_FIELD_NUMBER: _ClassVar[int]
    ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    RESULT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    SELECTED_FIELD_NUMBER: _ClassVar[int]
    TIED_FIELD_NUMBER: _ClassVar[int]
    function_id: str
    arguments: _containers.RepeatedCompositeFieldContainer[Value]
    result: Value
    error: str
    selected: bool
    tied: bool
    def __init__(self, function_id: _Optional[str] = ..., arguments: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., result: _Optional[_Union[Value, _Mapping]] = ..., error: _Optional[str] = ..., selected: _Optional[bool] = ..., tied: _Optional[bool] = ...) -> None: ...

class RunAnalysisRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id", "subject_symbol_id", "arguments", "named_arguments", "schedule", "engine", "tool_dry_run", "unit_system")
    class NamedArgumentsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    NAMED_ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    TOOL_DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    UNIT_SYSTEM_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    subject_symbol_id: str
    arguments: _containers.RepeatedCompositeFieldContainer[Value]
    named_arguments: _containers.MessageMap[str, Value]
    schedule: str
    engine: str
    tool_dry_run: bool
    unit_system: str
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ..., subject_symbol_id: _Optional[str] = ..., arguments: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., named_arguments: _Optional[_Mapping[str, Value]] = ..., schedule: _Optional[str] = ..., engine: _Optional[str] = ..., tool_dry_run: _Optional[bool] = ..., unit_system: _Optional[str] = ...) -> None: ...

class ToolDryRun(_message.Message):
    __slots__ = ("action", "tool", "version", "manifest", "executable", "protocol", "args", "env", "cwd", "stdin", "stdin_data", "input_file", "output_dir", "inputs", "outputs", "reply_source", "lines")
    ACTION_FIELD_NUMBER: _ClassVar[int]
    TOOL_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    MANIFEST_FIELD_NUMBER: _ClassVar[int]
    EXECUTABLE_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_FIELD_NUMBER: _ClassVar[int]
    ARGS_FIELD_NUMBER: _ClassVar[int]
    ENV_FIELD_NUMBER: _ClassVar[int]
    CWD_FIELD_NUMBER: _ClassVar[int]
    STDIN_FIELD_NUMBER: _ClassVar[int]
    STDIN_DATA_FIELD_NUMBER: _ClassVar[int]
    INPUT_FILE_FIELD_NUMBER: _ClassVar[int]
    OUTPUT_DIR_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    REPLY_SOURCE_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    action: str
    tool: str
    version: str
    manifest: str
    executable: str
    protocol: str
    args: _containers.RepeatedScalarFieldContainer[str]
    env: _containers.RepeatedScalarFieldContainer[str]
    cwd: str
    stdin: str
    stdin_data: str
    input_file: ToolDryRunFile
    output_dir: bool
    inputs: _containers.RepeatedCompositeFieldContainer[ToolDryRunInput]
    outputs: _containers.RepeatedCompositeFieldContainer[ToolDryRunOutput]
    reply_source: str
    lines: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, action: _Optional[str] = ..., tool: _Optional[str] = ..., version: _Optional[str] = ..., manifest: _Optional[str] = ..., executable: _Optional[str] = ..., protocol: _Optional[str] = ..., args: _Optional[_Iterable[str]] = ..., env: _Optional[_Iterable[str]] = ..., cwd: _Optional[str] = ..., stdin: _Optional[str] = ..., stdin_data: _Optional[str] = ..., input_file: _Optional[_Union[ToolDryRunFile, _Mapping]] = ..., output_dir: _Optional[bool] = ..., inputs: _Optional[_Iterable[_Union[ToolDryRunInput, _Mapping]]] = ..., outputs: _Optional[_Iterable[_Union[ToolDryRunOutput, _Mapping]]] = ..., reply_source: _Optional[str] = ..., lines: _Optional[_Iterable[str]] = ...) -> None: ...

class ToolDryRunFile(_message.Message):
    __slots__ = ("name", "format", "data")
    NAME_FIELD_NUMBER: _ClassVar[int]
    FORMAT_FIELD_NUMBER: _ClassVar[int]
    DATA_FIELD_NUMBER: _ClassVar[int]
    name: str
    format: str
    data: str
    def __init__(self, name: _Optional[str] = ..., format: _Optional[str] = ..., data: _Optional[str] = ...) -> None: ...

class ToolDryRunInput(_message.Message):
    __slots__ = ("variable", "parameter", "value", "unit")
    VARIABLE_FIELD_NUMBER: _ClassVar[int]
    PARAMETER_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    variable: str
    parameter: str
    value: str
    unit: str
    def __init__(self, variable: _Optional[str] = ..., parameter: _Optional[str] = ..., value: _Optional[str] = ..., unit: _Optional[str] = ...) -> None: ...

class ToolDryRunOutput(_message.Message):
    __slots__ = ("variable", "parameter")
    VARIABLE_FIELD_NUMBER: _ClassVar[int]
    PARAMETER_FIELD_NUMBER: _ClassVar[int]
    variable: str
    parameter: str
    def __init__(self, variable: _Optional[str] = ..., parameter: _Optional[str] = ...) -> None: ...

class RunAnalysisResponse(_message.Message):
    __slots__ = ("outputs", "verdicts", "instances", "error", "diagnostics", "failure_reason", "verification_verdicts", "outcomes", "exploration", "evaluations", "engine", "strength", "bounds", "tool_dry_run", "unit_system")
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    VERDICTS_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_VERDICTS_FIELD_NUMBER: _ClassVar[int]
    OUTCOMES_FIELD_NUMBER: _ClassVar[int]
    EXPLORATION_FIELD_NUMBER: _ClassVar[int]
    EVALUATIONS_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    TOOL_DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    UNIT_SYSTEM_FIELD_NUMBER: _ClassVar[int]
    outputs: _containers.RepeatedCompositeFieldContainer[CalcOutput]
    verdicts: _containers.RepeatedCompositeFieldContainer[Verdict]
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    failure_reason: FailureReason
    verification_verdicts: _containers.RepeatedCompositeFieldContainer[VerificationVerdict]
    outcomes: _containers.RepeatedCompositeFieldContainer[Outcome]
    exploration: ExplorationStatus
    evaluations: _containers.RepeatedCompositeFieldContainer[CaseEvaluation]
    engine: str
    strength: str
    bounds: _containers.RepeatedCompositeFieldContainer[Bound]
    tool_dry_run: ToolDryRun
    unit_system: str
    def __init__(self, outputs: _Optional[_Iterable[_Union[CalcOutput, _Mapping]]] = ..., verdicts: _Optional[_Iterable[_Union[Verdict, _Mapping]]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., verification_verdicts: _Optional[_Iterable[_Union[VerificationVerdict, _Mapping]]] = ..., outcomes: _Optional[_Iterable[_Union[Outcome, _Mapping]]] = ..., exploration: _Optional[_Union[ExplorationStatus, _Mapping]] = ..., evaluations: _Optional[_Iterable[_Union[CaseEvaluation, _Mapping]]] = ..., engine: _Optional[str] = ..., strength: _Optional[str] = ..., bounds: _Optional[_Iterable[_Union[Bound, _Mapping]]] = ..., tool_dry_run: _Optional[_Union[ToolDryRun, _Mapping]] = ..., unit_system: _Optional[str] = ...) -> None: ...

class ProbabilityRange(_message.Message):
    __slots__ = ("min", "max")
    MIN_FIELD_NUMBER: _ClassVar[int]
    MAX_FIELD_NUMBER: _ClassVar[int]
    min: float
    max: float
    def __init__(self, min: _Optional[float] = ..., max: _Optional[float] = ...) -> None: ...

class Outcome(_message.Message):
    __slots__ = ("outputs", "final_state", "states_visited", "error", "linearizations", "witness", "diagnostics", "probability", "probability_range")
    class OutputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    FINAL_STATE_FIELD_NUMBER: _ClassVar[int]
    STATES_VISITED_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    LINEARIZATIONS_FIELD_NUMBER: _ClassVar[int]
    WITNESS_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    PROBABILITY_FIELD_NUMBER: _ClassVar[int]
    PROBABILITY_RANGE_FIELD_NUMBER: _ClassVar[int]
    outputs: _containers.MessageMap[str, Value]
    final_state: str
    states_visited: _containers.RepeatedScalarFieldContainer[str]
    error: str
    linearizations: int
    witness: _containers.RepeatedScalarFieldContainer[str]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    probability: float
    probability_range: ProbabilityRange
    def __init__(self, outputs: _Optional[_Mapping[str, Value]] = ..., final_state: _Optional[str] = ..., states_visited: _Optional[_Iterable[str]] = ..., error: _Optional[str] = ..., linearizations: _Optional[int] = ..., witness: _Optional[_Iterable[str]] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., probability: _Optional[float] = ..., probability_range: _Optional[_Union[ProbabilityRange, _Mapping]] = ...) -> None: ...

class ExplorationStatus(_message.Message):
    __slots__ = ("complete", "runs", "budgets_hit", "runs_budget", "depth_budget", "probabilities_lower_bound", "failed_linearizations", "unenumerated", "coverage")
    COMPLETE_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    BUDGETS_HIT_FIELD_NUMBER: _ClassVar[int]
    RUNS_BUDGET_FIELD_NUMBER: _ClassVar[int]
    DEPTH_BUDGET_FIELD_NUMBER: _ClassVar[int]
    PROBABILITIES_LOWER_BOUND_FIELD_NUMBER: _ClassVar[int]
    FAILED_LINEARIZATIONS_FIELD_NUMBER: _ClassVar[int]
    UNENUMERATED_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    complete: bool
    runs: int
    budgets_hit: _containers.RepeatedScalarFieldContainer[str]
    runs_budget: int
    depth_budget: int
    probabilities_lower_bound: bool
    failed_linearizations: int
    unenumerated: _containers.RepeatedScalarFieldContainer[str]
    coverage: Coverage
    def __init__(self, complete: _Optional[bool] = ..., runs: _Optional[int] = ..., budgets_hit: _Optional[_Iterable[str]] = ..., runs_budget: _Optional[int] = ..., depth_budget: _Optional[int] = ..., probabilities_lower_bound: _Optional[bool] = ..., failed_linearizations: _Optional[int] = ..., unenumerated: _Optional[_Iterable[str]] = ..., coverage: _Optional[_Union[Coverage, _Mapping]] = ...) -> None: ...

class Coverage(_message.Message):
    __slots__ = ("states", "transitions")
    STATES_FIELD_NUMBER: _ClassVar[int]
    TRANSITIONS_FIELD_NUMBER: _ClassVar[int]
    states: _containers.RepeatedCompositeFieldContainer[CoverageEntry]
    transitions: _containers.RepeatedCompositeFieldContainer[CoverageEntry]
    def __init__(self, states: _Optional[_Iterable[_Union[CoverageEntry, _Mapping]]] = ..., transitions: _Optional[_Iterable[_Union[CoverageEntry, _Mapping]]] = ...) -> None: ...

class CoverageEntry(_message.Message):
    __slots__ = ("path", "declaration", "runs")
    PATH_FIELD_NUMBER: _ClassVar[int]
    DECLARATION_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    path: str
    declaration: str
    runs: int
    def __init__(self, path: _Optional[str] = ..., declaration: _Optional[str] = ..., runs: _Optional[int] = ...) -> None: ...

class CheckBehaviorRequest(_message.Message):
    __slots__ = ("model_hash", "action_symbol_id", "state_machine_symbol_id", "inputs", "performer_symbol_id", "check_property", "check_diverge", "check_input", "check_assume", "check_witness", "check_depth", "check_states", "check_unroll", "check_timeout", "engine")
    class InputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ACTION_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    STATE_MACHINE_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    PERFORMER_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    CHECK_PROPERTY_FIELD_NUMBER: _ClassVar[int]
    CHECK_DIVERGE_FIELD_NUMBER: _ClassVar[int]
    CHECK_INPUT_FIELD_NUMBER: _ClassVar[int]
    CHECK_ASSUME_FIELD_NUMBER: _ClassVar[int]
    CHECK_WITNESS_FIELD_NUMBER: _ClassVar[int]
    CHECK_DEPTH_FIELD_NUMBER: _ClassVar[int]
    CHECK_STATES_FIELD_NUMBER: _ClassVar[int]
    CHECK_UNROLL_FIELD_NUMBER: _ClassVar[int]
    CHECK_TIMEOUT_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    action_symbol_id: str
    state_machine_symbol_id: str
    inputs: _containers.MessageMap[str, Value]
    performer_symbol_id: str
    check_property: _containers.RepeatedScalarFieldContainer[str]
    check_diverge: _containers.RepeatedScalarFieldContainer[str]
    check_input: _containers.RepeatedScalarFieldContainer[str]
    check_assume: _containers.RepeatedScalarFieldContainer[str]
    check_witness: bool
    check_depth: int
    check_states: int
    check_unroll: int
    check_timeout: float
    engine: str
    def __init__(self, model_hash: _Optional[str] = ..., action_symbol_id: _Optional[str] = ..., state_machine_symbol_id: _Optional[str] = ..., inputs: _Optional[_Mapping[str, Value]] = ..., performer_symbol_id: _Optional[str] = ..., check_property: _Optional[_Iterable[str]] = ..., check_diverge: _Optional[_Iterable[str]] = ..., check_input: _Optional[_Iterable[str]] = ..., check_assume: _Optional[_Iterable[str]] = ..., check_witness: _Optional[bool] = ..., check_depth: _Optional[int] = ..., check_states: _Optional[int] = ..., check_unroll: _Optional[int] = ..., check_timeout: _Optional[float] = ..., engine: _Optional[str] = ...) -> None: ...

class CheckWitness(_message.Message):
    __slots__ = ("schedule", "draws", "choices", "inputs", "file_name", "file_content")
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    DRAWS_FIELD_NUMBER: _ClassVar[int]
    CHOICES_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    FILE_NAME_FIELD_NUMBER: _ClassVar[int]
    FILE_CONTENT_FIELD_NUMBER: _ClassVar[int]
    schedule: str
    draws: _containers.RepeatedScalarFieldContainer[str]
    choices: _containers.RepeatedScalarFieldContainer[str]
    inputs: _containers.RepeatedScalarFieldContainer[str]
    file_name: str
    file_content: str
    def __init__(self, schedule: _Optional[str] = ..., draws: _Optional[_Iterable[str]] = ..., choices: _Optional[_Iterable[str]] = ..., inputs: _Optional[_Iterable[str]] = ..., file_name: _Optional[str] = ..., file_content: _Optional[str] = ...) -> None: ...

class CheckViolation(_message.Message):
    __slots__ = ("kind", "property", "error", "depth", "probability", "witness", "text")
    KIND_FIELD_NUMBER: _ClassVar[int]
    PROPERTY_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DEPTH_FIELD_NUMBER: _ClassVar[int]
    PROBABILITY_FIELD_NUMBER: _ClassVar[int]
    WITNESS_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    kind: str
    property: str
    error: str
    depth: int
    probability: float
    witness: CheckWitness
    text: str
    def __init__(self, kind: _Optional[str] = ..., property: _Optional[str] = ..., error: _Optional[str] = ..., depth: _Optional[int] = ..., probability: _Optional[float] = ..., witness: _Optional[_Union[CheckWitness, _Mapping]] = ..., text: _Optional[str] = ...) -> None: ...

class CheckDivergentValue(_message.Message):
    __slots__ = ("value", "witness")
    VALUE_FIELD_NUMBER: _ClassVar[int]
    WITNESS_FIELD_NUMBER: _ClassVar[int]
    value: str
    witness: CheckWitness
    def __init__(self, value: _Optional[str] = ..., witness: _Optional[_Union[CheckWitness, _Mapping]] = ...) -> None: ...

class CheckDivergence(_message.Message):
    __slots__ = ("feature", "values")
    FEATURE_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    feature: str
    values: _containers.RepeatedCompositeFieldContainer[CheckDivergentValue]
    def __init__(self, feature: _Optional[str] = ..., values: _Optional[_Iterable[_Union[CheckDivergentValue, _Mapping]]] = ...) -> None: ...

class CheckFinal(_message.Message):
    __slots__ = ("outcome", "values", "witness")
    class ValuesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    OUTCOME_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    WITNESS_FIELD_NUMBER: _ClassVar[int]
    outcome: str
    values: _containers.ScalarMap[str, str]
    witness: CheckWitness
    def __init__(self, outcome: _Optional[str] = ..., values: _Optional[_Mapping[str, str]] = ..., witness: _Optional[_Union[CheckWitness, _Mapping]] = ...) -> None: ...

class CheckSearch(_message.Message):
    __slots__ = ("states", "moves", "max_depth", "bounds_hit", "horizon", "horizon_set", "mass_bounded", "notes", "scope", "status", "coverage")
    STATES_FIELD_NUMBER: _ClassVar[int]
    MOVES_FIELD_NUMBER: _ClassVar[int]
    MAX_DEPTH_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_HIT_FIELD_NUMBER: _ClassVar[int]
    HORIZON_FIELD_NUMBER: _ClassVar[int]
    HORIZON_SET_FIELD_NUMBER: _ClassVar[int]
    MASS_BOUNDED_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    COVERAGE_FIELD_NUMBER: _ClassVar[int]
    states: int
    moves: int
    max_depth: int
    bounds_hit: _containers.RepeatedScalarFieldContainer[str]
    horizon: float
    horizon_set: bool
    mass_bounded: bool
    notes: _containers.RepeatedScalarFieldContainer[str]
    scope: _containers.RepeatedScalarFieldContainer[str]
    status: str
    coverage: Coverage
    def __init__(self, states: _Optional[int] = ..., moves: _Optional[int] = ..., max_depth: _Optional[int] = ..., bounds_hit: _Optional[_Iterable[str]] = ..., horizon: _Optional[float] = ..., horizon_set: _Optional[bool] = ..., mass_bounded: _Optional[bool] = ..., notes: _Optional[_Iterable[str]] = ..., scope: _Optional[_Iterable[str]] = ..., status: _Optional[str] = ..., coverage: _Optional[_Union[Coverage, _Mapping]] = ...) -> None: ...

class CheckBehaviorResponse(_message.Message):
    __slots__ = ("verdict", "lines", "search", "violations", "divergences", "finals", "claim", "free_inputs", "assumptions", "witness", "contrast", "engine", "strength", "bounds", "reason", "error")
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    SEARCH_FIELD_NUMBER: _ClassVar[int]
    VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    DIVERGENCES_FIELD_NUMBER: _ClassVar[int]
    FINALS_FIELD_NUMBER: _ClassVar[int]
    CLAIM_FIELD_NUMBER: _ClassVar[int]
    FREE_INPUTS_FIELD_NUMBER: _ClassVar[int]
    ASSUMPTIONS_FIELD_NUMBER: _ClassVar[int]
    WITNESS_FIELD_NUMBER: _ClassVar[int]
    CONTRAST_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    verdict: str
    lines: _containers.RepeatedScalarFieldContainer[str]
    search: CheckSearch
    violations: _containers.RepeatedCompositeFieldContainer[CheckViolation]
    divergences: _containers.RepeatedCompositeFieldContainer[CheckDivergence]
    finals: _containers.RepeatedCompositeFieldContainer[CheckFinal]
    claim: str
    free_inputs: _containers.RepeatedScalarFieldContainer[str]
    assumptions: _containers.RepeatedScalarFieldContainer[str]
    witness: CheckWitness
    contrast: CheckWitness
    engine: str
    strength: str
    bounds: _containers.RepeatedCompositeFieldContainer[Bound]
    reason: str
    error: str
    def __init__(self, verdict: _Optional[str] = ..., lines: _Optional[_Iterable[str]] = ..., search: _Optional[_Union[CheckSearch, _Mapping]] = ..., violations: _Optional[_Iterable[_Union[CheckViolation, _Mapping]]] = ..., divergences: _Optional[_Iterable[_Union[CheckDivergence, _Mapping]]] = ..., finals: _Optional[_Iterable[_Union[CheckFinal, _Mapping]]] = ..., claim: _Optional[str] = ..., free_inputs: _Optional[_Iterable[str]] = ..., assumptions: _Optional[_Iterable[str]] = ..., witness: _Optional[_Union[CheckWitness, _Mapping]] = ..., contrast: _Optional[_Union[CheckWitness, _Mapping]] = ..., engine: _Optional[str] = ..., strength: _Optional[str] = ..., bounds: _Optional[_Iterable[_Union[Bound, _Mapping]]] = ..., reason: _Optional[str] = ..., error: _Optional[str] = ...) -> None: ...

class ListEnginesRequest(_message.Message):
    __slots__ = ("probe",)
    PROBE_FIELD_NUMBER: _ClassVar[int]
    probe: bool
    def __init__(self, probe: _Optional[bool] = ...) -> None: ...

class EngineInfo(_message.Message):
    __slots__ = ("name", "authority", "answers", "bounds", "process", "process_found", "ready", "unavailable", "kind", "protocol", "source", "command", "version", "served")
    NAME_FIELD_NUMBER: _ClassVar[int]
    AUTHORITY_FIELD_NUMBER: _ClassVar[int]
    ANSWERS_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    PROCESS_FIELD_NUMBER: _ClassVar[int]
    PROCESS_FOUND_FIELD_NUMBER: _ClassVar[int]
    READY_FIELD_NUMBER: _ClassVar[int]
    UNAVAILABLE_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    PROTOCOL_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    COMMAND_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    SERVED_FIELD_NUMBER: _ClassVar[int]
    name: str
    authority: str
    answers: _containers.RepeatedScalarFieldContainer[str]
    bounds: _containers.RepeatedScalarFieldContainer[str]
    process: str
    process_found: str
    ready: bool
    unavailable: str
    kind: str
    protocol: str
    source: str
    command: str
    version: str
    served: bool
    def __init__(self, name: _Optional[str] = ..., authority: _Optional[str] = ..., answers: _Optional[_Iterable[str]] = ..., bounds: _Optional[_Iterable[str]] = ..., process: _Optional[str] = ..., process_found: _Optional[str] = ..., ready: _Optional[bool] = ..., unavailable: _Optional[str] = ..., kind: _Optional[str] = ..., protocol: _Optional[str] = ..., source: _Optional[str] = ..., command: _Optional[str] = ..., version: _Optional[str] = ..., served: _Optional[bool] = ...) -> None: ...

class ListEnginesResponse(_message.Message):
    __slots__ = ("engines",)
    ENGINES_FIELD_NUMBER: _ClassVar[int]
    engines: _containers.RepeatedCompositeFieldContainer[EngineInfo]
    def __init__(self, engines: _Optional[_Iterable[_Union[EngineInfo, _Mapping]]] = ...) -> None: ...

class ParseFileRequest(_message.Message):
    __slots__ = ("file_path", "content", "content_hash", "language", "strict_conformance")
    FILE_PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    CONTENT_HASH_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    STRICT_CONFORMANCE_FIELD_NUMBER: _ClassVar[int]
    file_path: str
    content: str
    content_hash: str
    language: str
    strict_conformance: bool
    def __init__(self, file_path: _Optional[str] = ..., content: _Optional[str] = ..., content_hash: _Optional[str] = ..., language: _Optional[str] = ..., strict_conformance: _Optional[bool] = ...) -> None: ...

class SourceDocument(_message.Message):
    __slots__ = ("file_path", "content", "language", "name")
    FILE_PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    file_path: str
    content: str
    language: str
    name: str
    def __init__(self, file_path: _Optional[str] = ..., content: _Optional[str] = ..., language: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class ParseSourcesRequest(_message.Message):
    __slots__ = ("documents", "strict_conformance", "base_model_hash", "keep")
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    STRICT_CONFORMANCE_FIELD_NUMBER: _ClassVar[int]
    BASE_MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    KEEP_FIELD_NUMBER: _ClassVar[int]
    documents: _containers.RepeatedCompositeFieldContainer[SourceDocument]
    strict_conformance: bool
    base_model_hash: str
    keep: bool
    def __init__(self, documents: _Optional[_Iterable[_Union[SourceDocument, _Mapping]]] = ..., strict_conformance: _Optional[bool] = ..., base_model_hash: _Optional[str] = ..., keep: _Optional[bool] = ...) -> None: ...

class ParseSourcesResponse(_message.Message):
    __slots__ = ("model_hash", "roots", "diagnostics", "error", "affected")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ROOTS_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    AFFECTED_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    roots: _containers.RepeatedCompositeFieldContainer[SymbolInfo]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    error: str
    affected: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, model_hash: _Optional[str] = ..., roots: _Optional[_Iterable[_Union[SymbolInfo, _Mapping]]] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., error: _Optional[str] = ..., affected: _Optional[_Iterable[str]] = ...) -> None: ...

class ParseFileResponse(_message.Message):
    __slots__ = ("model_hash", "root", "diagnostics", "error")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ROOT_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    root: SymbolInfo
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    error: str
    def __init__(self, model_hash: _Optional[str] = ..., root: _Optional[_Union[SymbolInfo, _Mapping]] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., error: _Optional[str] = ...) -> None: ...

class GetSymbolRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id", "include_library_members", "resolve_name", "lookup", "member_of", "properties", "include_implied", "all_supertypes")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_LIBRARY_MEMBERS_FIELD_NUMBER: _ClassVar[int]
    RESOLVE_NAME_FIELD_NUMBER: _ClassVar[int]
    LOOKUP_FIELD_NUMBER: _ClassVar[int]
    MEMBER_OF_FIELD_NUMBER: _ClassVar[int]
    PROPERTIES_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_IMPLIED_FIELD_NUMBER: _ClassVar[int]
    ALL_SUPERTYPES_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    include_library_members: bool
    resolve_name: bool
    lookup: LookupKind
    member_of: str
    properties: _containers.RepeatedScalarFieldContainer[str]
    include_implied: bool
    all_supertypes: bool
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ..., include_library_members: _Optional[bool] = ..., resolve_name: _Optional[bool] = ..., lookup: _Optional[_Union[LookupKind, str]] = ..., member_of: _Optional[str] = ..., properties: _Optional[_Iterable[str]] = ..., include_implied: _Optional[bool] = ..., all_supertypes: _Optional[bool] = ...) -> None: ...

class SymbolResponse(_message.Message):
    __slots__ = ("symbol", "error", "excluded_documents")
    SYMBOL_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    EXCLUDED_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    symbol: SymbolInfo
    error: str
    excluded_documents: _containers.RepeatedCompositeFieldContainer[ExcludedDocument]
    def __init__(self, symbol: _Optional[_Union[SymbolInfo, _Mapping]] = ..., error: _Optional[str] = ..., excluded_documents: _Optional[_Iterable[_Union[ExcludedDocument, _Mapping]]] = ...) -> None: ...

class GetElementPropertiesRequest(_message.Message):
    __slots__ = ("model_hash", "element_id", "properties", "lookup", "include_implied")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    PROPERTIES_FIELD_NUMBER: _ClassVar[int]
    LOOKUP_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_IMPLIED_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    element_id: str
    properties: _containers.RepeatedScalarFieldContainer[str]
    lookup: LookupKind
    include_implied: bool
    def __init__(self, model_hash: _Optional[str] = ..., element_id: _Optional[str] = ..., properties: _Optional[_Iterable[str]] = ..., lookup: _Optional[_Union[LookupKind, str]] = ..., include_implied: _Optional[bool] = ...) -> None: ...

class GetElementPropertiesResponse(_message.Message):
    __slots__ = ("element", "properties", "error", "excluded_documents")
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    PROPERTIES_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    EXCLUDED_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    element: ElementRef
    properties: _containers.RepeatedCompositeFieldContainer[ElementProperty]
    error: str
    excluded_documents: _containers.RepeatedCompositeFieldContainer[ExcludedDocument]
    def __init__(self, element: _Optional[_Union[ElementRef, _Mapping]] = ..., properties: _Optional[_Iterable[_Union[ElementProperty, _Mapping]]] = ..., error: _Optional[str] = ..., excluded_documents: _Optional[_Iterable[_Union[ExcludedDocument, _Mapping]]] = ...) -> None: ...

class ExcludedDocument(_message.Message):
    __slots__ = ("document", "error")
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    document: str
    error: str
    def __init__(self, document: _Optional[str] = ..., error: _Optional[str] = ...) -> None: ...

class ElementRef(_message.Message):
    __slots__ = ("id", "qualified_name", "metaclass")
    ID_FIELD_NUMBER: _ClassVar[int]
    QUALIFIED_NAME_FIELD_NUMBER: _ClassVar[int]
    METACLASS_FIELD_NUMBER: _ClassVar[int]
    id: str
    qualified_name: str
    metaclass: str
    def __init__(self, id: _Optional[str] = ..., qualified_name: _Optional[str] = ..., metaclass: _Optional[str] = ...) -> None: ...

class ElementProperty(_message.Message):
    __slots__ = ("name", "defining_class", "many", "derived", "values", "unsupported")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DEFINING_CLASS_FIELD_NUMBER: _ClassVar[int]
    MANY_FIELD_NUMBER: _ClassVar[int]
    DERIVED_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    UNSUPPORTED_FIELD_NUMBER: _ClassVar[int]
    name: str
    defining_class: str
    many: bool
    derived: bool
    values: _containers.RepeatedCompositeFieldContainer[ElementPropertyValue]
    unsupported: str
    def __init__(self, name: _Optional[str] = ..., defining_class: _Optional[str] = ..., many: _Optional[bool] = ..., derived: _Optional[bool] = ..., values: _Optional[_Iterable[_Union[ElementPropertyValue, _Mapping]]] = ..., unsupported: _Optional[str] = ...) -> None: ...

class ElementPropertyValue(_message.Message):
    __slots__ = ("element", "string_value", "bool_value", "int_value", "real_value", "number")
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    STRING_VALUE_FIELD_NUMBER: _ClassVar[int]
    BOOL_VALUE_FIELD_NUMBER: _ClassVar[int]
    INT_VALUE_FIELD_NUMBER: _ClassVar[int]
    REAL_VALUE_FIELD_NUMBER: _ClassVar[int]
    NUMBER_FIELD_NUMBER: _ClassVar[int]
    element: ElementRef
    string_value: str
    bool_value: bool
    int_value: int
    real_value: float
    number: str
    def __init__(self, element: _Optional[_Union[ElementRef, _Mapping]] = ..., string_value: _Optional[str] = ..., bool_value: _Optional[bool] = ..., int_value: _Optional[int] = ..., real_value: _Optional[float] = ..., number: _Optional[str] = ...) -> None: ...

class DiagnosticsRequest(_message.Message):
    __slots__ = ("model_hash", "disable_lint", "enable_lint", "user_library", "strict_conformance")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    DISABLE_LINT_FIELD_NUMBER: _ClassVar[int]
    ENABLE_LINT_FIELD_NUMBER: _ClassVar[int]
    USER_LIBRARY_FIELD_NUMBER: _ClassVar[int]
    STRICT_CONFORMANCE_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    disable_lint: _containers.RepeatedScalarFieldContainer[str]
    enable_lint: _containers.RepeatedScalarFieldContainer[str]
    user_library: bool
    strict_conformance: bool
    def __init__(self, model_hash: _Optional[str] = ..., disable_lint: _Optional[_Iterable[str]] = ..., enable_lint: _Optional[_Iterable[str]] = ..., user_library: _Optional[bool] = ..., strict_conformance: _Optional[bool] = ...) -> None: ...

class DiagnosticsResponse(_message.Message):
    __slots__ = ("diagnostics", "error")
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    error: str
    def __init__(self, diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., error: _Optional[str] = ...) -> None: ...

class EvaluateRequest(_message.Message):
    __slots__ = ("model_hash", "expression", "context_symbol_id", "subject_symbol_id", "unit_system")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    EXPRESSION_FIELD_NUMBER: _ClassVar[int]
    CONTEXT_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    UNIT_SYSTEM_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    expression: str
    context_symbol_id: str
    subject_symbol_id: str
    unit_system: str
    def __init__(self, model_hash: _Optional[str] = ..., expression: _Optional[str] = ..., context_symbol_id: _Optional[str] = ..., subject_symbol_id: _Optional[str] = ..., unit_system: _Optional[str] = ...) -> None: ...

class EvaluateResponse(_message.Message):
    __slots__ = ("result", "error", "diagnostics", "unit_system")
    RESULT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    UNIT_SYSTEM_FIELD_NUMBER: _ClassVar[int]
    result: Value
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    unit_system: str
    def __init__(self, result: _Optional[_Union[Value, _Mapping]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., unit_system: _Optional[str] = ...) -> None: ...

class Instance(_message.Message):
    __slots__ = ("id", "type_symbol_id", "feature_values", "reached_by", "generation")
    class FeatureValuesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: FeatureValue
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[FeatureValue, _Mapping]] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    FEATURE_VALUES_FIELD_NUMBER: _ClassVar[int]
    REACHED_BY_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    id: int
    type_symbol_id: str
    feature_values: _containers.MessageMap[str, FeatureValue]
    reached_by: InstanceReach
    generation: int
    def __init__(self, id: _Optional[int] = ..., type_symbol_id: _Optional[str] = ..., feature_values: _Optional[_Mapping[str, FeatureValue]] = ..., reached_by: _Optional[_Union[InstanceReach, _Mapping]] = ..., generation: _Optional[int] = ...) -> None: ...

class InstanceReach(_message.Message):
    __slots__ = ("instance_id", "feature_name", "feature_symbol_id", "index", "path")
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    FEATURE_NAME_FIELD_NUMBER: _ClassVar[int]
    FEATURE_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    INDEX_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    instance_id: int
    feature_name: str
    feature_symbol_id: str
    index: int
    path: str
    def __init__(self, instance_id: _Optional[int] = ..., feature_name: _Optional[str] = ..., feature_symbol_id: _Optional[str] = ..., index: _Optional[int] = ..., path: _Optional[str] = ...) -> None: ...

class FeatureValue(_message.Message):
    __slots__ = ("feature_name", "value", "values", "materialized", "error", "order_dependent")
    FEATURE_NAME_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    MATERIALIZED_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    ORDER_DEPENDENT_FIELD_NUMBER: _ClassVar[int]
    feature_name: str
    value: Value
    values: _containers.RepeatedCompositeFieldContainer[Value]
    materialized: bool
    error: str
    order_dependent: int
    def __init__(self, feature_name: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ..., values: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., materialized: _Optional[bool] = ..., error: _Optional[str] = ..., order_dependent: _Optional[int] = ...) -> None: ...

class InstantiateRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ...) -> None: ...

class InstantiateResponse(_message.Message):
    __slots__ = ("instance", "error", "diagnostics", "instances")
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ...) -> None: ...

class GetInstanceRequest(_message.Message):
    __slots__ = ("model_hash", "object")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    OBJECT_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    object: DocumentObject
    def __init__(self, model_hash: _Optional[str] = ..., object: _Optional[_Union[DocumentObject, _Mapping]] = ...) -> None: ...

class GetInstanceResponse(_message.Message):
    __slots__ = ("instance", "instances", "error", "diagnostics")
    INSTANCE_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    instance: Instance
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, instance: _Optional[_Union[Instance, _Mapping]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class InstancePathsRequest(_message.Message):
    __slots__ = ("model_hash", "object")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    OBJECT_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    object: DocumentObject
    def __init__(self, model_hash: _Optional[str] = ..., object: _Optional[_Union[DocumentObject, _Mapping]] = ...) -> None: ...

class InstancePathsResponse(_message.Message):
    __slots__ = ("paths", "truncated", "error", "diagnostics", "generation")
    PATHS_FIELD_NUMBER: _ClassVar[int]
    TRUNCATED_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    paths: _containers.RepeatedCompositeFieldContainer[InstancePath]
    truncated: bool
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    generation: int
    def __init__(self, paths: _Optional[_Iterable[_Union[InstancePath, _Mapping]]] = ..., truncated: _Optional[bool] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., generation: _Optional[int] = ...) -> None: ...

class InstancePath(_message.Message):
    __slots__ = ("root", "path", "steps")
    ROOT_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    STEPS_FIELD_NUMBER: _ClassVar[int]
    root: InstanceRoot
    path: str
    steps: _containers.RepeatedCompositeFieldContainer[InstancePathStep]
    def __init__(self, root: _Optional[_Union[InstanceRoot, _Mapping]] = ..., path: _Optional[str] = ..., steps: _Optional[_Iterable[_Union[InstancePathStep, _Mapping]]] = ...) -> None: ...

class InstanceRoot(_message.Message):
    __slots__ = ("instance_id", "symbol_id")
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    instance_id: int
    symbol_id: str
    def __init__(self, instance_id: _Optional[int] = ..., symbol_id: _Optional[str] = ...) -> None: ...

class InstancePathStep(_message.Message):
    __slots__ = ("feature_name", "feature_symbol_id", "index", "instance_id")
    FEATURE_NAME_FIELD_NUMBER: _ClassVar[int]
    FEATURE_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    INDEX_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    feature_name: str
    feature_symbol_id: str
    index: int
    instance_id: int
    def __init__(self, feature_name: _Optional[str] = ..., feature_symbol_id: _Optional[str] = ..., index: _Optional[int] = ..., instance_id: _Optional[int] = ...) -> None: ...

class ExecuteActionRequest(_message.Message):
    __slots__ = ("model_hash", "action_symbol_id", "inputs", "schedule", "performer_symbol_id", "advance", "seed", "draws", "clock_step", "trace", "events", "unit_system")
    class InputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ACTION_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    PERFORMER_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ADVANCE_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    DRAWS_FIELD_NUMBER: _ClassVar[int]
    CLOCK_STEP_FIELD_NUMBER: _ClassVar[int]
    TRACE_FIELD_NUMBER: _ClassVar[int]
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    UNIT_SYSTEM_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    action_symbol_id: str
    inputs: _containers.MessageMap[str, Value]
    schedule: str
    performer_symbol_id: str
    advance: float
    seed: int
    draws: str
    clock_step: float
    trace: bool
    events: _containers.RepeatedScalarFieldContainer[str]
    unit_system: str
    def __init__(self, model_hash: _Optional[str] = ..., action_symbol_id: _Optional[str] = ..., inputs: _Optional[_Mapping[str, Value]] = ..., schedule: _Optional[str] = ..., performer_symbol_id: _Optional[str] = ..., advance: _Optional[float] = ..., seed: _Optional[int] = ..., draws: _Optional[str] = ..., clock_step: _Optional[float] = ..., trace: _Optional[bool] = ..., events: _Optional[_Iterable[str]] = ..., unit_system: _Optional[str] = ...) -> None: ...

class ExecuteActionResponse(_message.Message):
    __slots__ = ("outputs", "error", "diagnostics", "outcomes", "exploration", "final_time", "performer_attributes", "order_dependent", "trace", "trace_dropped", "unit_system")
    class OutputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    class PerformerAttributesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    class OrderDependentEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    OUTCOMES_FIELD_NUMBER: _ClassVar[int]
    EXPLORATION_FIELD_NUMBER: _ClassVar[int]
    FINAL_TIME_FIELD_NUMBER: _ClassVar[int]
    PERFORMER_ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
    ORDER_DEPENDENT_FIELD_NUMBER: _ClassVar[int]
    TRACE_FIELD_NUMBER: _ClassVar[int]
    TRACE_DROPPED_FIELD_NUMBER: _ClassVar[int]
    UNIT_SYSTEM_FIELD_NUMBER: _ClassVar[int]
    outputs: _containers.MessageMap[str, Value]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    outcomes: _containers.RepeatedCompositeFieldContainer[Outcome]
    exploration: ExplorationStatus
    final_time: float
    performer_attributes: _containers.MessageMap[str, Value]
    order_dependent: _containers.ScalarMap[str, int]
    trace: _containers.RepeatedCompositeFieldContainer[DocumentEvent]
    trace_dropped: int
    unit_system: str
    def __init__(self, outputs: _Optional[_Mapping[str, Value]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., outcomes: _Optional[_Iterable[_Union[Outcome, _Mapping]]] = ..., exploration: _Optional[_Union[ExplorationStatus, _Mapping]] = ..., final_time: _Optional[float] = ..., performer_attributes: _Optional[_Mapping[str, Value]] = ..., order_dependent: _Optional[_Mapping[str, int]] = ..., trace: _Optional[_Iterable[_Union[DocumentEvent, _Mapping]]] = ..., trace_dropped: _Optional[int] = ..., unit_system: _Optional[str] = ...) -> None: ...

class ExecuteStateRequest(_message.Message):
    __slots__ = ("model_hash", "state_machine_symbol_id", "events", "schedule", "performer_symbol_id", "trace", "advance", "seed", "draws", "clock_step")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    STATE_MACHINE_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    EVENTS_FIELD_NUMBER: _ClassVar[int]
    SCHEDULE_FIELD_NUMBER: _ClassVar[int]
    PERFORMER_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    TRACE_FIELD_NUMBER: _ClassVar[int]
    ADVANCE_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    DRAWS_FIELD_NUMBER: _ClassVar[int]
    CLOCK_STEP_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    state_machine_symbol_id: str
    events: _containers.RepeatedScalarFieldContainer[str]
    schedule: str
    performer_symbol_id: str
    trace: bool
    advance: float
    seed: int
    draws: str
    clock_step: float
    def __init__(self, model_hash: _Optional[str] = ..., state_machine_symbol_id: _Optional[str] = ..., events: _Optional[_Iterable[str]] = ..., schedule: _Optional[str] = ..., performer_symbol_id: _Optional[str] = ..., trace: _Optional[bool] = ..., advance: _Optional[float] = ..., seed: _Optional[int] = ..., draws: _Optional[str] = ..., clock_step: _Optional[float] = ...) -> None: ...

class ExecuteStateResponse(_message.Message):
    __slots__ = ("states_visited", "final_context", "error", "diagnostics", "outcomes", "exploration", "final_time", "trace", "trace_dropped", "order_dependent")
    class FinalContextEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    class OrderDependentEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: int
        def __init__(self, key: _Optional[str] = ..., value: _Optional[int] = ...) -> None: ...
    STATES_VISITED_FIELD_NUMBER: _ClassVar[int]
    FINAL_CONTEXT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    OUTCOMES_FIELD_NUMBER: _ClassVar[int]
    EXPLORATION_FIELD_NUMBER: _ClassVar[int]
    FINAL_TIME_FIELD_NUMBER: _ClassVar[int]
    TRACE_FIELD_NUMBER: _ClassVar[int]
    TRACE_DROPPED_FIELD_NUMBER: _ClassVar[int]
    ORDER_DEPENDENT_FIELD_NUMBER: _ClassVar[int]
    states_visited: _containers.RepeatedScalarFieldContainer[str]
    final_context: _containers.MessageMap[str, Value]
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    outcomes: _containers.RepeatedCompositeFieldContainer[Outcome]
    exploration: ExplorationStatus
    final_time: float
    trace: _containers.RepeatedCompositeFieldContainer[DocumentEvent]
    trace_dropped: int
    order_dependent: _containers.ScalarMap[str, int]
    def __init__(self, states_visited: _Optional[_Iterable[str]] = ..., final_context: _Optional[_Mapping[str, Value]] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., outcomes: _Optional[_Iterable[_Union[Outcome, _Mapping]]] = ..., exploration: _Optional[_Union[ExplorationStatus, _Mapping]] = ..., final_time: _Optional[float] = ..., trace: _Optional[_Iterable[_Union[DocumentEvent, _Mapping]]] = ..., trace_dropped: _Optional[int] = ..., order_dependent: _Optional[_Mapping[str, int]] = ...) -> None: ...

class ConvertProjection(_message.Message):
    __slots__ = ("qualified_names", "metaclasses", "annotation_types")
    QUALIFIED_NAMES_FIELD_NUMBER: _ClassVar[int]
    METACLASSES_FIELD_NUMBER: _ClassVar[int]
    ANNOTATION_TYPES_FIELD_NUMBER: _ClassVar[int]
    qualified_names: _containers.RepeatedScalarFieldContainer[str]
    metaclasses: _containers.RepeatedScalarFieldContainer[str]
    annotation_types: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, qualified_names: _Optional[_Iterable[str]] = ..., metaclasses: _Optional[_Iterable[str]] = ..., annotation_types: _Optional[_Iterable[str]] = ...) -> None: ...

class ConvertRequest(_message.Message):
    __slots__ = ("file_path", "content", "model_hash", "from_format", "to_format", "tolerate_syntax_errors", "id_form", "documents", "compact", "omit_derived", "keep_derived", "include_check_diagnostics", "include_library_stubs", "inherited_members", "projection")
    FILE_PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    FROM_FORMAT_FIELD_NUMBER: _ClassVar[int]
    TO_FORMAT_FIELD_NUMBER: _ClassVar[int]
    TOLERATE_SYNTAX_ERRORS_FIELD_NUMBER: _ClassVar[int]
    ID_FORM_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    COMPACT_FIELD_NUMBER: _ClassVar[int]
    OMIT_DERIVED_FIELD_NUMBER: _ClassVar[int]
    KEEP_DERIVED_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_CHECK_DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    INCLUDE_LIBRARY_STUBS_FIELD_NUMBER: _ClassVar[int]
    INHERITED_MEMBERS_FIELD_NUMBER: _ClassVar[int]
    PROJECTION_FIELD_NUMBER: _ClassVar[int]
    file_path: str
    content: str
    model_hash: str
    from_format: str
    to_format: str
    tolerate_syntax_errors: bool
    id_form: str
    documents: _containers.RepeatedScalarFieldContainer[str]
    compact: bool
    omit_derived: bool
    keep_derived: _containers.RepeatedScalarFieldContainer[str]
    include_check_diagnostics: bool
    include_library_stubs: bool
    inherited_members: bool
    projection: ConvertProjection
    def __init__(self, file_path: _Optional[str] = ..., content: _Optional[str] = ..., model_hash: _Optional[str] = ..., from_format: _Optional[str] = ..., to_format: _Optional[str] = ..., tolerate_syntax_errors: _Optional[bool] = ..., id_form: _Optional[str] = ..., documents: _Optional[_Iterable[str]] = ..., compact: _Optional[bool] = ..., omit_derived: _Optional[bool] = ..., keep_derived: _Optional[_Iterable[str]] = ..., include_check_diagnostics: _Optional[bool] = ..., include_library_stubs: _Optional[bool] = ..., inherited_members: _Optional[bool] = ..., projection: _Optional[_Union[ConvertProjection, _Mapping]] = ...) -> None: ...

class ConvertResponse(_message.Message):
    __slots__ = ("content", "from_format", "to_format", "error", "diagnostics", "experimental", "experimental_notice", "library_references", "stability")
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    FROM_FORMAT_FIELD_NUMBER: _ClassVar[int]
    TO_FORMAT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    EXPERIMENTAL_FIELD_NUMBER: _ClassVar[int]
    EXPERIMENTAL_NOTICE_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_REFERENCES_FIELD_NUMBER: _ClassVar[int]
    STABILITY_FIELD_NUMBER: _ClassVar[int]
    content: str
    from_format: str
    to_format: str
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    experimental: bool
    experimental_notice: str
    library_references: _containers.RepeatedCompositeFieldContainer[LibraryReference]
    stability: StabilityStatus
    def __init__(self, content: _Optional[str] = ..., from_format: _Optional[str] = ..., to_format: _Optional[str] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., experimental: _Optional[bool] = ..., experimental_notice: _Optional[str] = ..., library_references: _Optional[_Iterable[_Union[LibraryReference, _Mapping]]] = ..., stability: _Optional[_Union[StabilityStatus, str]] = ...) -> None: ...

class LibraryReference(_message.Message):
    __slots__ = ("id", "qualified_name", "type", "library_path")
    ID_FIELD_NUMBER: _ClassVar[int]
    QUALIFIED_NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_PATH_FIELD_NUMBER: _ClassVar[int]
    id: str
    qualified_name: str
    type: str
    library_path: str
    def __init__(self, id: _Optional[str] = ..., qualified_name: _Optional[str] = ..., type: _Optional[str] = ..., library_path: _Optional[str] = ...) -> None: ...

class MigrateRequest(_message.Message):
    __slots__ = ("file_path", "content", "from_format", "to_format", "report", "results", "layout_path", "layout_content", "image_base_url", "strict", "project_id")
    FILE_PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    FROM_FORMAT_FIELD_NUMBER: _ClassVar[int]
    TO_FORMAT_FIELD_NUMBER: _ClassVar[int]
    REPORT_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    LAYOUT_PATH_FIELD_NUMBER: _ClassVar[int]
    LAYOUT_CONTENT_FIELD_NUMBER: _ClassVar[int]
    IMAGE_BASE_URL_FIELD_NUMBER: _ClassVar[int]
    STRICT_FIELD_NUMBER: _ClassVar[int]
    PROJECT_ID_FIELD_NUMBER: _ClassVar[int]
    file_path: str
    content: bytes
    from_format: str
    to_format: str
    report: bool
    results: bool
    layout_path: str
    layout_content: str
    image_base_url: str
    strict: bool
    project_id: str
    def __init__(self, file_path: _Optional[str] = ..., content: _Optional[bytes] = ..., from_format: _Optional[str] = ..., to_format: _Optional[str] = ..., report: _Optional[bool] = ..., results: _Optional[bool] = ..., layout_path: _Optional[str] = ..., layout_content: _Optional[str] = ..., image_base_url: _Optional[str] = ..., strict: _Optional[bool] = ..., project_id: _Optional[str] = ...) -> None: ...

class MigrateResponse(_message.Message):
    __slots__ = ("content", "from_format", "to_format", "error", "experimental", "experimental_notice", "report", "results", "files", "stability")
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    FROM_FORMAT_FIELD_NUMBER: _ClassVar[int]
    TO_FORMAT_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    EXPERIMENTAL_FIELD_NUMBER: _ClassVar[int]
    EXPERIMENTAL_NOTICE_FIELD_NUMBER: _ClassVar[int]
    REPORT_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    FILES_FIELD_NUMBER: _ClassVar[int]
    STABILITY_FIELD_NUMBER: _ClassVar[int]
    content: str
    from_format: str
    to_format: str
    error: str
    experimental: bool
    experimental_notice: str
    report: MigrationReport
    results: str
    files: _containers.RepeatedCompositeFieldContainer[MigrationFile]
    stability: StabilityStatus
    def __init__(self, content: _Optional[str] = ..., from_format: _Optional[str] = ..., to_format: _Optional[str] = ..., error: _Optional[str] = ..., experimental: _Optional[bool] = ..., experimental_notice: _Optional[str] = ..., report: _Optional[_Union[MigrationReport, _Mapping]] = ..., results: _Optional[str] = ..., files: _Optional[_Iterable[_Union[MigrationFile, _Mapping]]] = ..., stability: _Optional[_Union[StabilityStatus, str]] = ...) -> None: ...

class MigrationReport(_message.Message):
    __slots__ = ("source", "exporter", "summary", "mapped", "approximated", "unmapped", "skipped", "entries", "text")
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    EXPORTER_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    MAPPED_FIELD_NUMBER: _ClassVar[int]
    APPROXIMATED_FIELD_NUMBER: _ClassVar[int]
    UNMAPPED_FIELD_NUMBER: _ClassVar[int]
    SKIPPED_FIELD_NUMBER: _ClassVar[int]
    ENTRIES_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    source: str
    exporter: str
    summary: str
    mapped: int
    approximated: int
    unmapped: int
    skipped: int
    entries: _containers.RepeatedCompositeFieldContainer[MigrationEntry]
    text: str
    def __init__(self, source: _Optional[str] = ..., exporter: _Optional[str] = ..., summary: _Optional[str] = ..., mapped: _Optional[int] = ..., approximated: _Optional[int] = ..., unmapped: _Optional[int] = ..., skipped: _Optional[int] = ..., entries: _Optional[_Iterable[_Union[MigrationEntry, _Mapping]]] = ..., text: _Optional[str] = ...) -> None: ...

class MigrationEntry(_message.Message):
    __slots__ = ("id", "kind", "name", "target", "verdict", "note")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    NOTE_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    name: str
    target: str
    verdict: str
    note: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., name: _Optional[str] = ..., target: _Optional[str] = ..., verdict: _Optional[str] = ..., note: _Optional[str] = ...) -> None: ...

class MigrationFile(_message.Message):
    __slots__ = ("path", "content")
    PATH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    path: str
    content: bytes
    def __init__(self, path: _Optional[str] = ..., content: _Optional[bytes] = ...) -> None: ...

class ApplyEditsRequest(_message.Message):
    __slots__ = ("model_hash", "operations", "document", "accept_documents")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    OPERATIONS_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    operations: _containers.RepeatedCompositeFieldContainer[EditOperation]
    document: str
    accept_documents: bool
    def __init__(self, model_hash: _Optional[str] = ..., operations: _Optional[_Iterable[_Union[EditOperation, _Mapping]]] = ..., document: _Optional[str] = ..., accept_documents: _Optional[bool] = ...) -> None: ...

class EditOperation(_message.Message):
    __slots__ = ("set_value", "rename", "add_member", "delete", "move", "add_connection", "add_satisfy", "add_requirement_constraint", "add_transition", "add_import", "add_documentation", "add_verify", "add_metadata", "add_sequence", "add_metadata_prefix", "add_comment", "add_note")
    SET_VALUE_FIELD_NUMBER: _ClassVar[int]
    RENAME_FIELD_NUMBER: _ClassVar[int]
    ADD_MEMBER_FIELD_NUMBER: _ClassVar[int]
    DELETE_FIELD_NUMBER: _ClassVar[int]
    MOVE_FIELD_NUMBER: _ClassVar[int]
    ADD_CONNECTION_FIELD_NUMBER: _ClassVar[int]
    ADD_SATISFY_FIELD_NUMBER: _ClassVar[int]
    ADD_REQUIREMENT_CONSTRAINT_FIELD_NUMBER: _ClassVar[int]
    ADD_TRANSITION_FIELD_NUMBER: _ClassVar[int]
    ADD_IMPORT_FIELD_NUMBER: _ClassVar[int]
    ADD_DOCUMENTATION_FIELD_NUMBER: _ClassVar[int]
    ADD_VERIFY_FIELD_NUMBER: _ClassVar[int]
    ADD_METADATA_FIELD_NUMBER: _ClassVar[int]
    ADD_SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    ADD_METADATA_PREFIX_FIELD_NUMBER: _ClassVar[int]
    ADD_COMMENT_FIELD_NUMBER: _ClassVar[int]
    ADD_NOTE_FIELD_NUMBER: _ClassVar[int]
    set_value: SetValueEdit
    rename: RenameEdit
    add_member: AddMemberEdit
    delete: DeleteEdit
    move: MoveEdit
    add_connection: AddConnectionEdit
    add_satisfy: AddSatisfyEdit
    add_requirement_constraint: AddRequirementConstraintEdit
    add_transition: AddTransitionEdit
    add_import: AddImportEdit
    add_documentation: AddDocumentationEdit
    add_verify: AddVerifyEdit
    add_metadata: AddMetadataEdit
    add_sequence: AddSequenceEdit
    add_metadata_prefix: AddMetadataPrefixEdit
    add_comment: AddCommentEdit
    add_note: AddNoteEdit
    def __init__(self, set_value: _Optional[_Union[SetValueEdit, _Mapping]] = ..., rename: _Optional[_Union[RenameEdit, _Mapping]] = ..., add_member: _Optional[_Union[AddMemberEdit, _Mapping]] = ..., delete: _Optional[_Union[DeleteEdit, _Mapping]] = ..., move: _Optional[_Union[MoveEdit, _Mapping]] = ..., add_connection: _Optional[_Union[AddConnectionEdit, _Mapping]] = ..., add_satisfy: _Optional[_Union[AddSatisfyEdit, _Mapping]] = ..., add_requirement_constraint: _Optional[_Union[AddRequirementConstraintEdit, _Mapping]] = ..., add_transition: _Optional[_Union[AddTransitionEdit, _Mapping]] = ..., add_import: _Optional[_Union[AddImportEdit, _Mapping]] = ..., add_documentation: _Optional[_Union[AddDocumentationEdit, _Mapping]] = ..., add_verify: _Optional[_Union[AddVerifyEdit, _Mapping]] = ..., add_metadata: _Optional[_Union[AddMetadataEdit, _Mapping]] = ..., add_sequence: _Optional[_Union[AddSequenceEdit, _Mapping]] = ..., add_metadata_prefix: _Optional[_Union[AddMetadataPrefixEdit, _Mapping]] = ..., add_comment: _Optional[_Union[AddCommentEdit, _Mapping]] = ..., add_note: _Optional[_Union[AddNoteEdit, _Mapping]] = ...) -> None: ...

class AddMemberEdit(_message.Message):
    __slots__ = ("owner", "kind", "name", "type", "multiplicity", "value", "specializes", "is_abstract", "redefines", "is_default", "direction", "metadata_prefixes", "doc", "body_expression")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    MULTIPLICITY_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    SPECIALIZES_FIELD_NUMBER: _ClassVar[int]
    IS_ABSTRACT_FIELD_NUMBER: _ClassVar[int]
    REDEFINES_FIELD_NUMBER: _ClassVar[int]
    IS_DEFAULT_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    METADATA_PREFIXES_FIELD_NUMBER: _ClassVar[int]
    DOC_FIELD_NUMBER: _ClassVar[int]
    BODY_EXPRESSION_FIELD_NUMBER: _ClassVar[int]
    owner: str
    kind: str
    name: str
    type: str
    multiplicity: str
    value: str
    specializes: _containers.RepeatedScalarFieldContainer[str]
    is_abstract: bool
    redefines: _containers.RepeatedScalarFieldContainer[str]
    is_default: bool
    direction: str
    metadata_prefixes: _containers.RepeatedScalarFieldContainer[str]
    doc: str
    body_expression: str
    def __init__(self, owner: _Optional[str] = ..., kind: _Optional[str] = ..., name: _Optional[str] = ..., type: _Optional[str] = ..., multiplicity: _Optional[str] = ..., value: _Optional[str] = ..., specializes: _Optional[_Iterable[str]] = ..., is_abstract: _Optional[bool] = ..., redefines: _Optional[_Iterable[str]] = ..., is_default: _Optional[bool] = ..., direction: _Optional[str] = ..., metadata_prefixes: _Optional[_Iterable[str]] = ..., doc: _Optional[str] = ..., body_expression: _Optional[str] = ...) -> None: ...

class AddSatisfyEdit(_message.Message):
    __slots__ = ("owner", "requirement", "satisfying_feature", "is_asserted", "is_negated")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENT_FIELD_NUMBER: _ClassVar[int]
    SATISFYING_FEATURE_FIELD_NUMBER: _ClassVar[int]
    IS_ASSERTED_FIELD_NUMBER: _ClassVar[int]
    IS_NEGATED_FIELD_NUMBER: _ClassVar[int]
    owner: str
    requirement: str
    satisfying_feature: str
    is_asserted: bool
    is_negated: bool
    def __init__(self, owner: _Optional[str] = ..., requirement: _Optional[str] = ..., satisfying_feature: _Optional[str] = ..., is_asserted: _Optional[bool] = ..., is_negated: _Optional[bool] = ...) -> None: ...

class AddRequirementConstraintEdit(_message.Message):
    __slots__ = ("owner", "kind", "expression", "name")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    EXPRESSION_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    owner: str
    kind: str
    expression: str
    name: str
    def __init__(self, owner: _Optional[str] = ..., kind: _Optional[str] = ..., expression: _Optional[str] = ..., name: _Optional[str] = ...) -> None: ...

class AddTransitionEdit(_message.Message):
    __slots__ = ("owner", "name", "source", "target", "trigger", "guard", "effect", "initial")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    TRIGGER_FIELD_NUMBER: _ClassVar[int]
    GUARD_FIELD_NUMBER: _ClassVar[int]
    EFFECT_FIELD_NUMBER: _ClassVar[int]
    INITIAL_FIELD_NUMBER: _ClassVar[int]
    owner: str
    name: str
    source: str
    target: str
    trigger: str
    guard: str
    effect: str
    initial: bool
    def __init__(self, owner: _Optional[str] = ..., name: _Optional[str] = ..., source: _Optional[str] = ..., target: _Optional[str] = ..., trigger: _Optional[str] = ..., guard: _Optional[str] = ..., effect: _Optional[str] = ..., initial: _Optional[bool] = ...) -> None: ...

class AddVerifyEdit(_message.Message):
    __slots__ = ("owner", "requirement")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    REQUIREMENT_FIELD_NUMBER: _ClassVar[int]
    owner: str
    requirement: str
    def __init__(self, owner: _Optional[str] = ..., requirement: _Optional[str] = ...) -> None: ...

class MetadataFeatureValue(_message.Message):
    __slots__ = ("feature", "value")
    FEATURE_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    feature: str
    value: str
    def __init__(self, feature: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class AddMetadataEdit(_message.Message):
    __slots__ = ("owner", "metadata_type", "name", "about", "values", "shorthand")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    METADATA_TYPE_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ABOUT_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    SHORTHAND_FIELD_NUMBER: _ClassVar[int]
    owner: str
    metadata_type: str
    name: str
    about: _containers.RepeatedScalarFieldContainer[str]
    values: _containers.RepeatedCompositeFieldContainer[MetadataFeatureValue]
    shorthand: bool
    def __init__(self, owner: _Optional[str] = ..., metadata_type: _Optional[str] = ..., name: _Optional[str] = ..., about: _Optional[_Iterable[str]] = ..., values: _Optional[_Iterable[_Union[MetadataFeatureValue, _Mapping]]] = ..., shorthand: _Optional[bool] = ...) -> None: ...

class AddMetadataPrefixEdit(_message.Message):
    __slots__ = ("target", "metadata_type")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    METADATA_TYPE_FIELD_NUMBER: _ClassVar[int]
    target: str
    metadata_type: str
    def __init__(self, target: _Optional[str] = ..., metadata_type: _Optional[str] = ...) -> None: ...

class AddImportEdit(_message.Message):
    __slots__ = ("owner", "visibility", "target", "is_recursive", "is_import_all", "filters")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    VISIBILITY_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    IS_RECURSIVE_FIELD_NUMBER: _ClassVar[int]
    IS_IMPORT_ALL_FIELD_NUMBER: _ClassVar[int]
    FILTERS_FIELD_NUMBER: _ClassVar[int]
    owner: str
    visibility: str
    target: str
    is_recursive: bool
    is_import_all: bool
    filters: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, owner: _Optional[str] = ..., visibility: _Optional[str] = ..., target: _Optional[str] = ..., is_recursive: _Optional[bool] = ..., is_import_all: _Optional[bool] = ..., filters: _Optional[_Iterable[str]] = ...) -> None: ...

class AddDocumentationEdit(_message.Message):
    __slots__ = ("target", "body", "name", "locale", "replace")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    LOCALE_FIELD_NUMBER: _ClassVar[int]
    REPLACE_FIELD_NUMBER: _ClassVar[int]
    target: str
    body: str
    name: str
    locale: str
    replace: bool
    def __init__(self, target: _Optional[str] = ..., body: _Optional[str] = ..., name: _Optional[str] = ..., locale: _Optional[str] = ..., replace: _Optional[bool] = ...) -> None: ...

class AddCommentEdit(_message.Message):
    __slots__ = ("owner", "body", "name", "about", "locale")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    ABOUT_FIELD_NUMBER: _ClassVar[int]
    LOCALE_FIELD_NUMBER: _ClassVar[int]
    owner: str
    body: str
    name: str
    about: _containers.RepeatedScalarFieldContainer[str]
    locale: str
    def __init__(self, owner: _Optional[str] = ..., body: _Optional[str] = ..., name: _Optional[str] = ..., about: _Optional[_Iterable[str]] = ..., locale: _Optional[str] = ...) -> None: ...

class AddNoteEdit(_message.Message):
    __slots__ = ("target", "text")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    target: str
    text: str
    def __init__(self, target: _Optional[str] = ..., text: _Optional[str] = ...) -> None: ...

class AddSequenceEdit(_message.Message):
    __slots__ = ("owner", "keyword", "ref", "member_kind", "member_name", "type", "after", "condition", "value", "target", "via", "until", "body", "else_body", "multiplicity", "parameter")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KEYWORD_FIELD_NUMBER: _ClassVar[int]
    REF_FIELD_NUMBER: _ClassVar[int]
    MEMBER_KIND_FIELD_NUMBER: _ClassVar[int]
    MEMBER_NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    AFTER_FIELD_NUMBER: _ClassVar[int]
    CONDITION_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    VIA_FIELD_NUMBER: _ClassVar[int]
    UNTIL_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    ELSE_BODY_FIELD_NUMBER: _ClassVar[int]
    MULTIPLICITY_FIELD_NUMBER: _ClassVar[int]
    PARAMETER_FIELD_NUMBER: _ClassVar[int]
    owner: str
    keyword: str
    ref: str
    member_kind: str
    member_name: str
    type: str
    after: str
    condition: str
    value: str
    target: str
    via: str
    until: str
    body: _containers.RepeatedCompositeFieldContainer[AddSequenceEdit]
    else_body: _containers.RepeatedCompositeFieldContainer[AddSequenceEdit]
    multiplicity: str
    parameter: str
    def __init__(self, owner: _Optional[str] = ..., keyword: _Optional[str] = ..., ref: _Optional[str] = ..., member_kind: _Optional[str] = ..., member_name: _Optional[str] = ..., type: _Optional[str] = ..., after: _Optional[str] = ..., condition: _Optional[str] = ..., value: _Optional[str] = ..., target: _Optional[str] = ..., via: _Optional[str] = ..., until: _Optional[str] = ..., body: _Optional[_Iterable[_Union[AddSequenceEdit, _Mapping]]] = ..., else_body: _Optional[_Iterable[_Union[AddSequenceEdit, _Mapping]]] = ..., multiplicity: _Optional[str] = ..., parameter: _Optional[str] = ...) -> None: ...

class AddConnectionEdit(_message.Message):
    __slots__ = ("owner", "kind", "from_end", "to_end", "name", "type")
    OWNER_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    FROM_END_FIELD_NUMBER: _ClassVar[int]
    TO_END_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    owner: str
    kind: str
    from_end: str
    to_end: str
    name: str
    type: str
    def __init__(self, owner: _Optional[str] = ..., kind: _Optional[str] = ..., from_end: _Optional[str] = ..., to_end: _Optional[str] = ..., name: _Optional[str] = ..., type: _Optional[str] = ...) -> None: ...

class DeleteEdit(_message.Message):
    __slots__ = ("target", "cascade")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    CASCADE_FIELD_NUMBER: _ClassVar[int]
    target: str
    cascade: bool
    def __init__(self, target: _Optional[str] = ..., cascade: _Optional[bool] = ...) -> None: ...

class MoveEdit(_message.Message):
    __slots__ = ("target", "owner")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    target: str
    owner: str
    def __init__(self, target: _Optional[str] = ..., owner: _Optional[str] = ...) -> None: ...

class SetValueEdit(_message.Message):
    __slots__ = ("target", "value")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    target: str
    value: str
    def __init__(self, target: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class RenameEdit(_message.Message):
    __slots__ = ("target", "new_name")
    TARGET_FIELD_NUMBER: _ClassVar[int]
    NEW_NAME_FIELD_NUMBER: _ClassVar[int]
    target: str
    new_name: str
    def __init__(self, target: _Optional[str] = ..., new_name: _Optional[str] = ...) -> None: ...

class ApplyEditsResponse(_message.Message):
    __slots__ = ("content", "applied", "error", "failure", "diagnostics", "referring_elements", "documents", "referrers")
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    APPLIED_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    REFERRING_ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    REFERRERS_FIELD_NUMBER: _ClassVar[int]
    content: str
    applied: _containers.RepeatedCompositeFieldContainer[AppliedEdit]
    error: str
    failure: EditFailure
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    referring_elements: _containers.RepeatedScalarFieldContainer[str]
    documents: _containers.RepeatedCompositeFieldContainer[EditedDocument]
    referrers: _containers.RepeatedCompositeFieldContainer[Referrer]
    def __init__(self, content: _Optional[str] = ..., applied: _Optional[_Iterable[_Union[AppliedEdit, _Mapping]]] = ..., error: _Optional[str] = ..., failure: _Optional[_Union[EditFailure, str]] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., referring_elements: _Optional[_Iterable[str]] = ..., documents: _Optional[_Iterable[_Union[EditedDocument, _Mapping]]] = ..., referrers: _Optional[_Iterable[_Union[Referrer, _Mapping]]] = ...) -> None: ...

class EditedDocument(_message.Message):
    __slots__ = ("name", "content")
    NAME_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    name: str
    content: str
    def __init__(self, name: _Optional[str] = ..., content: _Optional[str] = ...) -> None: ...

class Referrer(_message.Message):
    __slots__ = ("name", "document")
    NAME_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    name: str
    document: str
    def __init__(self, name: _Optional[str] = ..., document: _Optional[str] = ...) -> None: ...

class AppliedEdit(_message.Message):
    __slots__ = ("operation_index", "target", "offset", "length", "old_text", "new_text", "document")
    OPERATION_INDEX_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    OFFSET_FIELD_NUMBER: _ClassVar[int]
    LENGTH_FIELD_NUMBER: _ClassVar[int]
    OLD_TEXT_FIELD_NUMBER: _ClassVar[int]
    NEW_TEXT_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    operation_index: int
    target: str
    offset: int
    length: int
    old_text: str
    new_text: str
    document: str
    def __init__(self, operation_index: _Optional[int] = ..., target: _Optional[str] = ..., offset: _Optional[int] = ..., length: _Optional[int] = ..., old_text: _Optional[str] = ..., new_text: _Optional[str] = ..., document: _Optional[str] = ...) -> None: ...

class SymbolInfo(_message.Message):
    __slots__ = ("id", "name", "kind", "metadata", "child_ids", "attributes", "type_info", "multiplicity", "specializations", "withheld_library_attributes", "members", "withheld_library_members", "annotating_metadata_ids", "short_name", "owner_id", "metaclass", "is_individual", "is_composite", "is_reference", "is_end", "value", "documentation", "comments", "textual_representations", "annotated_element_ids", "annotating", "properties", "all_supertypes")
    class MetadataEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    METADATA_FIELD_NUMBER: _ClassVar[int]
    CHILD_IDS_FIELD_NUMBER: _ClassVar[int]
    ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
    TYPE_INFO_FIELD_NUMBER: _ClassVar[int]
    MULTIPLICITY_FIELD_NUMBER: _ClassVar[int]
    SPECIALIZATIONS_FIELD_NUMBER: _ClassVar[int]
    WITHHELD_LIBRARY_ATTRIBUTES_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    WITHHELD_LIBRARY_MEMBERS_FIELD_NUMBER: _ClassVar[int]
    ANNOTATING_METADATA_IDS_FIELD_NUMBER: _ClassVar[int]
    SHORT_NAME_FIELD_NUMBER: _ClassVar[int]
    OWNER_ID_FIELD_NUMBER: _ClassVar[int]
    METACLASS_FIELD_NUMBER: _ClassVar[int]
    IS_INDIVIDUAL_FIELD_NUMBER: _ClassVar[int]
    IS_COMPOSITE_FIELD_NUMBER: _ClassVar[int]
    IS_REFERENCE_FIELD_NUMBER: _ClassVar[int]
    IS_END_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTATION_FIELD_NUMBER: _ClassVar[int]
    COMMENTS_FIELD_NUMBER: _ClassVar[int]
    TEXTUAL_REPRESENTATIONS_FIELD_NUMBER: _ClassVar[int]
    ANNOTATED_ELEMENT_IDS_FIELD_NUMBER: _ClassVar[int]
    ANNOTATING_FIELD_NUMBER: _ClassVar[int]
    PROPERTIES_FIELD_NUMBER: _ClassVar[int]
    ALL_SUPERTYPES_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    kind: str
    metadata: _containers.ScalarMap[str, str]
    child_ids: _containers.RepeatedScalarFieldContainer[str]
    attributes: _containers.RepeatedCompositeFieldContainer[AttributeInfo]
    type_info: TypeInfo
    multiplicity: MultiplicityInfo
    specializations: _containers.RepeatedCompositeFieldContainer[Specialization]
    withheld_library_attributes: int
    members: _containers.RepeatedCompositeFieldContainer[MemberInfo]
    withheld_library_members: int
    annotating_metadata_ids: _containers.RepeatedScalarFieldContainer[str]
    short_name: str
    owner_id: str
    metaclass: str
    is_individual: bool
    is_composite: bool
    is_reference: bool
    is_end: bool
    value: FeatureValueInfo
    documentation: _containers.RepeatedCompositeFieldContainer[AnnotationInfo]
    comments: _containers.RepeatedCompositeFieldContainer[AnnotationInfo]
    textual_representations: _containers.RepeatedCompositeFieldContainer[AnnotationInfo]
    annotated_element_ids: _containers.RepeatedScalarFieldContainer[str]
    annotating: bool
    properties: _containers.RepeatedCompositeFieldContainer[ElementProperty]
    all_supertypes: _containers.RepeatedCompositeFieldContainer[TypeRef]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[str] = ..., metadata: _Optional[_Mapping[str, str]] = ..., child_ids: _Optional[_Iterable[str]] = ..., attributes: _Optional[_Iterable[_Union[AttributeInfo, _Mapping]]] = ..., type_info: _Optional[_Union[TypeInfo, _Mapping]] = ..., multiplicity: _Optional[_Union[MultiplicityInfo, _Mapping]] = ..., specializations: _Optional[_Iterable[_Union[Specialization, _Mapping]]] = ..., withheld_library_attributes: _Optional[int] = ..., members: _Optional[_Iterable[_Union[MemberInfo, _Mapping]]] = ..., withheld_library_members: _Optional[int] = ..., annotating_metadata_ids: _Optional[_Iterable[str]] = ..., short_name: _Optional[str] = ..., owner_id: _Optional[str] = ..., metaclass: _Optional[str] = ..., is_individual: _Optional[bool] = ..., is_composite: _Optional[bool] = ..., is_reference: _Optional[bool] = ..., is_end: _Optional[bool] = ..., value: _Optional[_Union[FeatureValueInfo, _Mapping]] = ..., documentation: _Optional[_Iterable[_Union[AnnotationInfo, _Mapping]]] = ..., comments: _Optional[_Iterable[_Union[AnnotationInfo, _Mapping]]] = ..., textual_representations: _Optional[_Iterable[_Union[AnnotationInfo, _Mapping]]] = ..., annotated_element_ids: _Optional[_Iterable[str]] = ..., annotating: _Optional[bool] = ..., properties: _Optional[_Iterable[_Union[ElementProperty, _Mapping]]] = ..., all_supertypes: _Optional[_Iterable[_Union[TypeRef, _Mapping]]] = ...) -> None: ...

class FeatureValueInfo(_message.Message):
    __slots__ = ("is_default", "is_initial", "expression_id")
    IS_DEFAULT_FIELD_NUMBER: _ClassVar[int]
    IS_INITIAL_FIELD_NUMBER: _ClassVar[int]
    EXPRESSION_ID_FIELD_NUMBER: _ClassVar[int]
    is_default: bool
    is_initial: bool
    expression_id: str
    def __init__(self, is_default: _Optional[bool] = ..., is_initial: _Optional[bool] = ..., expression_id: _Optional[str] = ...) -> None: ...

class AnnotationInfo(_message.Message):
    __slots__ = ("id", "body", "locale", "language")
    ID_FIELD_NUMBER: _ClassVar[int]
    BODY_FIELD_NUMBER: _ClassVar[int]
    LOCALE_FIELD_NUMBER: _ClassVar[int]
    LANGUAGE_FIELD_NUMBER: _ClassVar[int]
    id: str
    body: str
    locale: str
    language: str
    def __init__(self, id: _Optional[str] = ..., body: _Optional[str] = ..., locale: _Optional[str] = ..., language: _Optional[str] = ...) -> None: ...

class MemberInfo(_message.Message):
    __slots__ = ("id", "name", "kind", "inherited", "inherited_from", "library")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    INHERITED_FIELD_NUMBER: _ClassVar[int]
    INHERITED_FROM_FIELD_NUMBER: _ClassVar[int]
    LIBRARY_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    kind: str
    inherited: bool
    inherited_from: str
    library: bool
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[str] = ..., inherited: _Optional[bool] = ..., inherited_from: _Optional[str] = ..., library: _Optional[bool] = ...) -> None: ...

class Specialization(_message.Message):
    __slots__ = ("kind", "declared", "target_id", "target_kind", "target_qualified_name")
    KIND_FIELD_NUMBER: _ClassVar[int]
    DECLARED_FIELD_NUMBER: _ClassVar[int]
    TARGET_ID_FIELD_NUMBER: _ClassVar[int]
    TARGET_KIND_FIELD_NUMBER: _ClassVar[int]
    TARGET_QUALIFIED_NAME_FIELD_NUMBER: _ClassVar[int]
    kind: str
    declared: str
    target_id: str
    target_kind: str
    target_qualified_name: str
    def __init__(self, kind: _Optional[str] = ..., declared: _Optional[str] = ..., target_id: _Optional[str] = ..., target_kind: _Optional[str] = ..., target_qualified_name: _Optional[str] = ...) -> None: ...

class TypeInfo(_message.Message):
    __slots__ = ("declared", "resolved_id", "resolved_kind", "primitive", "primitive_source", "quantity", "unit", "types", "resolved_qualified_name")
    DECLARED_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_ID_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_KIND_FIELD_NUMBER: _ClassVar[int]
    PRIMITIVE_FIELD_NUMBER: _ClassVar[int]
    PRIMITIVE_SOURCE_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    TYPES_FIELD_NUMBER: _ClassVar[int]
    RESOLVED_QUALIFIED_NAME_FIELD_NUMBER: _ClassVar[int]
    declared: str
    resolved_id: str
    resolved_kind: str
    primitive: str
    primitive_source: str
    quantity: bool
    unit: str
    types: _containers.RepeatedCompositeFieldContainer[TypeRef]
    resolved_qualified_name: str
    def __init__(self, declared: _Optional[str] = ..., resolved_id: _Optional[str] = ..., resolved_kind: _Optional[str] = ..., primitive: _Optional[str] = ..., primitive_source: _Optional[str] = ..., quantity: _Optional[bool] = ..., unit: _Optional[str] = ..., types: _Optional[_Iterable[_Union[TypeRef, _Mapping]]] = ..., resolved_qualified_name: _Optional[str] = ...) -> None: ...

class TypeRef(_message.Message):
    __slots__ = ("id", "kind")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ...) -> None: ...

class MultiplicityInfo(_message.Message):
    __slots__ = ("lower", "upper")
    LOWER_FIELD_NUMBER: _ClassVar[int]
    UPPER_FIELD_NUMBER: _ClassVar[int]
    lower: str
    upper: str
    def __init__(self, lower: _Optional[str] = ..., upper: _Optional[str] = ...) -> None: ...

class AttributeInfo(_message.Message):
    __slots__ = ("name", "type", "value", "unit")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    name: str
    type: str
    value: Value
    unit: str
    def __init__(self, name: _Optional[str] = ..., type: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ..., unit: _Optional[str] = ...) -> None: ...

class Value(_message.Message):
    __slots__ = ("int_value", "real_value", "bool_value", "string_value", "instance_id", "sequence", "null", "quantity", "enum_literal", "unset", "complex", "array", "vector", "vector_quantity", "measurement_ref", "infinity", "function", "set", "tensor_quantity", "metaobject", "undetermined", "big_int_value", "rational_value", "coordinate_frame", "coordinate_transformation")
    INT_VALUE_FIELD_NUMBER: _ClassVar[int]
    REAL_VALUE_FIELD_NUMBER: _ClassVar[int]
    BOOL_VALUE_FIELD_NUMBER: _ClassVar[int]
    STRING_VALUE_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    NULL_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    ENUM_LITERAL_FIELD_NUMBER: _ClassVar[int]
    UNSET_FIELD_NUMBER: _ClassVar[int]
    COMPLEX_FIELD_NUMBER: _ClassVar[int]
    ARRAY_FIELD_NUMBER: _ClassVar[int]
    VECTOR_FIELD_NUMBER: _ClassVar[int]
    VECTOR_QUANTITY_FIELD_NUMBER: _ClassVar[int]
    MEASUREMENT_REF_FIELD_NUMBER: _ClassVar[int]
    INFINITY_FIELD_NUMBER: _ClassVar[int]
    FUNCTION_FIELD_NUMBER: _ClassVar[int]
    SET_FIELD_NUMBER: _ClassVar[int]
    TENSOR_QUANTITY_FIELD_NUMBER: _ClassVar[int]
    METAOBJECT_FIELD_NUMBER: _ClassVar[int]
    UNDETERMINED_FIELD_NUMBER: _ClassVar[int]
    BIG_INT_VALUE_FIELD_NUMBER: _ClassVar[int]
    RATIONAL_VALUE_FIELD_NUMBER: _ClassVar[int]
    COORDINATE_FRAME_FIELD_NUMBER: _ClassVar[int]
    COORDINATE_TRANSFORMATION_FIELD_NUMBER: _ClassVar[int]
    int_value: int
    real_value: float
    bool_value: bool
    string_value: str
    instance_id: int
    sequence: ValueSequence
    null: str
    quantity: Quantity
    enum_literal: EnumLiteral
    unset: bool
    complex: Complex
    array: Array
    vector: Vector
    vector_quantity: VectorQuantity
    measurement_ref: MeasurementRef
    infinity: bool
    function: Function
    set: ValueSet
    tensor_quantity: TensorQuantity
    metaobject: Metaobject
    undetermined: Undetermined
    big_int_value: str
    rational_value: Rational
    coordinate_frame: CoordinateFrame
    coordinate_transformation: CoordinateTransformation
    def __init__(self, int_value: _Optional[int] = ..., real_value: _Optional[float] = ..., bool_value: _Optional[bool] = ..., string_value: _Optional[str] = ..., instance_id: _Optional[int] = ..., sequence: _Optional[_Union[ValueSequence, _Mapping]] = ..., null: _Optional[str] = ..., quantity: _Optional[_Union[Quantity, _Mapping]] = ..., enum_literal: _Optional[_Union[EnumLiteral, _Mapping]] = ..., unset: _Optional[bool] = ..., complex: _Optional[_Union[Complex, _Mapping]] = ..., array: _Optional[_Union[Array, _Mapping]] = ..., vector: _Optional[_Union[Vector, _Mapping]] = ..., vector_quantity: _Optional[_Union[VectorQuantity, _Mapping]] = ..., measurement_ref: _Optional[_Union[MeasurementRef, _Mapping]] = ..., infinity: _Optional[bool] = ..., function: _Optional[_Union[Function, _Mapping]] = ..., set: _Optional[_Union[ValueSet, _Mapping]] = ..., tensor_quantity: _Optional[_Union[TensorQuantity, _Mapping]] = ..., metaobject: _Optional[_Union[Metaobject, _Mapping]] = ..., undetermined: _Optional[_Union[Undetermined, _Mapping]] = ..., big_int_value: _Optional[str] = ..., rational_value: _Optional[_Union[Rational, _Mapping]] = ..., coordinate_frame: _Optional[_Union[CoordinateFrame, _Mapping]] = ..., coordinate_transformation: _Optional[_Union[CoordinateTransformation, _Mapping]] = ...) -> None: ...

class CoordinateFrame(_message.Message):
    __slots__ = ("name", "frame_id", "type_id", "instance_id", "dimensions", "axes", "transformation", "scale")
    NAME_FIELD_NUMBER: _ClassVar[int]
    FRAME_ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    DIMENSIONS_FIELD_NUMBER: _ClassVar[int]
    AXES_FIELD_NUMBER: _ClassVar[int]
    TRANSFORMATION_FIELD_NUMBER: _ClassVar[int]
    SCALE_FIELD_NUMBER: _ClassVar[int]
    name: str
    frame_id: str
    type_id: str
    instance_id: int
    dimensions: _containers.RepeatedScalarFieldContainer[int]
    axes: _containers.RepeatedCompositeFieldContainer[MeasurementRef]
    transformation: CoordinateTransformation
    scale: MeasurementScale
    def __init__(self, name: _Optional[str] = ..., frame_id: _Optional[str] = ..., type_id: _Optional[str] = ..., instance_id: _Optional[int] = ..., dimensions: _Optional[_Iterable[int]] = ..., axes: _Optional[_Iterable[_Union[MeasurementRef, _Mapping]]] = ..., transformation: _Optional[_Union[CoordinateTransformation, _Mapping]] = ..., scale: _Optional[_Union[MeasurementScale, _Mapping]] = ...) -> None: ...

class MeasurementScale(_message.Message):
    __slots__ = ("unit", "mapping")
    UNIT_FIELD_NUMBER: _ClassVar[int]
    MAPPING_FIELD_NUMBER: _ClassVar[int]
    unit: MeasurementRef
    mapping: QuantityValueMapping
    def __init__(self, unit: _Optional[_Union[MeasurementRef, _Mapping]] = ..., mapping: _Optional[_Union[QuantityValueMapping, _Mapping]] = ...) -> None: ...

class QuantityValueMapping(_message.Message):
    __slots__ = ("mapped", "reference")
    MAPPED_FIELD_NUMBER: _ClassVar[int]
    REFERENCE_FIELD_NUMBER: _ClassVar[int]
    mapped: Quantity
    reference: Quantity
    def __init__(self, mapped: _Optional[_Union[Quantity, _Mapping]] = ..., reference: _Optional[_Union[Quantity, _Mapping]] = ...) -> None: ...

class CoordinateTransformation(_message.Message):
    __slots__ = ("name", "transformation_id", "type_id", "instance_id", "source", "target", "placement", "sequence", "affine", "pose")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TRANSFORMATION_ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_ID_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    PLACEMENT_FIELD_NUMBER: _ClassVar[int]
    SEQUENCE_FIELD_NUMBER: _ClassVar[int]
    AFFINE_FIELD_NUMBER: _ClassVar[int]
    POSE_FIELD_NUMBER: _ClassVar[int]
    name: str
    transformation_id: str
    type_id: str
    instance_id: int
    source: CoordinateFrame
    target: CoordinateFrame
    placement: FramePlacement
    sequence: TranslationRotationSequence
    affine: AffineTransformation3d
    pose: FramePose
    def __init__(self, name: _Optional[str] = ..., transformation_id: _Optional[str] = ..., type_id: _Optional[str] = ..., instance_id: _Optional[int] = ..., source: _Optional[_Union[CoordinateFrame, _Mapping]] = ..., target: _Optional[_Union[CoordinateFrame, _Mapping]] = ..., placement: _Optional[_Union[FramePlacement, _Mapping]] = ..., sequence: _Optional[_Union[TranslationRotationSequence, _Mapping]] = ..., affine: _Optional[_Union[AffineTransformation3d, _Mapping]] = ..., pose: _Optional[_Union[FramePose, _Mapping]] = ...) -> None: ...

class FramePose(_message.Message):
    __slots__ = ("origin", "basis")
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    BASIS_FIELD_NUMBER: _ClassVar[int]
    origin: _containers.RepeatedScalarFieldContainer[float]
    basis: _containers.RepeatedScalarFieldContainer[float]
    def __init__(self, origin: _Optional[_Iterable[float]] = ..., basis: _Optional[_Iterable[float]] = ...) -> None: ...

class FramePlacement(_message.Message):
    __slots__ = ("origin", "basis_directions")
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    BASIS_DIRECTIONS_FIELD_NUMBER: _ClassVar[int]
    origin: Value
    basis_directions: _containers.RepeatedCompositeFieldContainer[Value]
    def __init__(self, origin: _Optional[_Union[Value, _Mapping]] = ..., basis_directions: _Optional[_Iterable[_Union[Value, _Mapping]]] = ...) -> None: ...

class TranslationRotationSequence(_message.Message):
    __slots__ = ("steps",)
    STEPS_FIELD_NUMBER: _ClassVar[int]
    steps: _containers.RepeatedCompositeFieldContainer[FrameStep]
    def __init__(self, steps: _Optional[_Iterable[_Union[FrameStep, _Mapping]]] = ...) -> None: ...

class FrameStep(_message.Message):
    __slots__ = ("translation", "rotation", "instance_id")
    TRANSLATION_FIELD_NUMBER: _ClassVar[int]
    ROTATION_FIELD_NUMBER: _ClassVar[int]
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    translation: Value
    rotation: FrameRotation
    instance_id: int
    def __init__(self, translation: _Optional[_Union[Value, _Mapping]] = ..., rotation: _Optional[_Union[FrameRotation, _Mapping]] = ..., instance_id: _Optional[int] = ...) -> None: ...

class FrameRotation(_message.Message):
    __slots__ = ("axis_direction", "angle", "is_intrinsic")
    AXIS_DIRECTION_FIELD_NUMBER: _ClassVar[int]
    ANGLE_FIELD_NUMBER: _ClassVar[int]
    IS_INTRINSIC_FIELD_NUMBER: _ClassVar[int]
    axis_direction: Value
    angle: Quantity
    is_intrinsic: bool
    def __init__(self, axis_direction: _Optional[_Union[Value, _Mapping]] = ..., angle: _Optional[_Union[Quantity, _Mapping]] = ..., is_intrinsic: _Optional[bool] = ...) -> None: ...

class AffineTransformation3d(_message.Message):
    __slots__ = ("rotation", "translation")
    ROTATION_FIELD_NUMBER: _ClassVar[int]
    TRANSLATION_FIELD_NUMBER: _ClassVar[int]
    rotation: _containers.RepeatedScalarFieldContainer[float]
    translation: _containers.RepeatedScalarFieldContainer[float]
    def __init__(self, rotation: _Optional[_Iterable[float]] = ..., translation: _Optional[_Iterable[float]] = ...) -> None: ...

class Rational(_message.Message):
    __slots__ = ("numerator", "denominator")
    NUMERATOR_FIELD_NUMBER: _ClassVar[int]
    DENOMINATOR_FIELD_NUMBER: _ClassVar[int]
    numerator: str
    denominator: str
    def __init__(self, numerator: _Optional[str] = ..., denominator: _Optional[str] = ...) -> None: ...

class Metaobject(_message.Message):
    __slots__ = ("element_id", "metaclass_id")
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    METACLASS_ID_FIELD_NUMBER: _ClassVar[int]
    element_id: str
    metaclass_id: str
    def __init__(self, element_id: _Optional[str] = ..., metaclass_id: _Optional[str] = ...) -> None: ...

class Undetermined(_message.Message):
    __slots__ = ("reason", "count")
    REASON_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    reason: str
    count: MultiplicityInfo
    def __init__(self, reason: _Optional[str] = ..., count: _Optional[_Union[MultiplicityInfo, _Mapping]] = ...) -> None: ...

class Function(_message.Message):
    __slots__ = ("calc_id", "self_id")
    CALC_ID_FIELD_NUMBER: _ClassVar[int]
    SELF_ID_FIELD_NUMBER: _ClassVar[int]
    calc_id: str
    self_id: int
    def __init__(self, calc_id: _Optional[str] = ..., self_id: _Optional[int] = ...) -> None: ...

class ValueSet(_message.Message):
    __slots__ = ("elements",)
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    elements: _containers.RepeatedCompositeFieldContainer[Value]
    def __init__(self, elements: _Optional[_Iterable[_Union[Value, _Mapping]]] = ...) -> None: ...

class TensorQuantity(_message.Message):
    __slots__ = ("dimensions", "components")
    DIMENSIONS_FIELD_NUMBER: _ClassVar[int]
    COMPONENTS_FIELD_NUMBER: _ClassVar[int]
    dimensions: _containers.RepeatedScalarFieldContainer[int]
    components: _containers.RepeatedCompositeFieldContainer[Quantity]
    def __init__(self, dimensions: _Optional[_Iterable[int]] = ..., components: _Optional[_Iterable[_Union[Quantity, _Mapping]]] = ...) -> None: ...

class Array(_message.Message):
    __slots__ = ("dimensions", "elements")
    DIMENSIONS_FIELD_NUMBER: _ClassVar[int]
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    dimensions: _containers.RepeatedScalarFieldContainer[int]
    elements: _containers.RepeatedCompositeFieldContainer[Value]
    def __init__(self, dimensions: _Optional[_Iterable[int]] = ..., elements: _Optional[_Iterable[_Union[Value, _Mapping]]] = ...) -> None: ...

class Vector(_message.Message):
    __slots__ = ("components",)
    COMPONENTS_FIELD_NUMBER: _ClassVar[int]
    components: _containers.RepeatedCompositeFieldContainer[Value]
    def __init__(self, components: _Optional[_Iterable[_Union[Value, _Mapping]]] = ...) -> None: ...

class VectorQuantity(_message.Message):
    __slots__ = ("components",)
    COMPONENTS_FIELD_NUMBER: _ClassVar[int]
    components: _containers.RepeatedCompositeFieldContainer[Quantity]
    def __init__(self, components: _Optional[_Iterable[_Union[Quantity, _Mapping]]] = ...) -> None: ...

class Complex(_message.Message):
    __slots__ = ("real", "imaginary")
    REAL_FIELD_NUMBER: _ClassVar[int]
    IMAGINARY_FIELD_NUMBER: _ClassVar[int]
    real: float
    imaginary: float
    def __init__(self, real: _Optional[float] = ..., imaginary: _Optional[float] = ...) -> None: ...

class EnumLiteral(_message.Message):
    __slots__ = ("literal_id", "enumeration_id", "name", "value")
    LITERAL_ID_FIELD_NUMBER: _ClassVar[int]
    ENUMERATION_ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    literal_id: str
    enumeration_id: str
    name: str
    value: Value
    def __init__(self, literal_id: _Optional[str] = ..., enumeration_id: _Optional[str] = ..., name: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...

class ValueSequence(_message.Message):
    __slots__ = ("elements",)
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    elements: _containers.RepeatedCompositeFieldContainer[Value]
    def __init__(self, elements: _Optional[_Iterable[_Union[Value, _Mapping]]] = ...) -> None: ...

class Quantity(_message.Message):
    __slots__ = ("int_magnitude", "real_magnitude", "big_int_magnitude", "rational_magnitude", "unit", "unit_term", "value_type")
    INT_MAGNITUDE_FIELD_NUMBER: _ClassVar[int]
    REAL_MAGNITUDE_FIELD_NUMBER: _ClassVar[int]
    BIG_INT_MAGNITUDE_FIELD_NUMBER: _ClassVar[int]
    RATIONAL_MAGNITUDE_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    UNIT_TERM_FIELD_NUMBER: _ClassVar[int]
    VALUE_TYPE_FIELD_NUMBER: _ClassVar[int]
    int_magnitude: int
    real_magnitude: float
    big_int_magnitude: str
    rational_magnitude: Rational
    unit: str
    unit_term: UnitTerm
    value_type: str
    def __init__(self, int_magnitude: _Optional[int] = ..., real_magnitude: _Optional[float] = ..., big_int_magnitude: _Optional[str] = ..., rational_magnitude: _Optional[_Union[Rational, _Mapping]] = ..., unit: _Optional[str] = ..., unit_term: _Optional[_Union[UnitTerm, _Mapping]] = ..., value_type: _Optional[str] = ...) -> None: ...

class MeasurementRef(_message.Message):
    __slots__ = ("unit", "unit_term", "unit_id")
    UNIT_FIELD_NUMBER: _ClassVar[int]
    UNIT_TERM_FIELD_NUMBER: _ClassVar[int]
    UNIT_ID_FIELD_NUMBER: _ClassVar[int]
    unit: str
    unit_term: UnitTerm
    unit_id: str
    def __init__(self, unit: _Optional[str] = ..., unit_term: _Optional[_Union[UnitTerm, _Mapping]] = ..., unit_id: _Optional[str] = ...) -> None: ...

class UnitTerm(_message.Message):
    __slots__ = ("scale_num", "scale_den", "factors")
    SCALE_NUM_FIELD_NUMBER: _ClassVar[int]
    SCALE_DEN_FIELD_NUMBER: _ClassVar[int]
    FACTORS_FIELD_NUMBER: _ClassVar[int]
    scale_num: float
    scale_den: float
    factors: _containers.RepeatedCompositeFieldContainer[UnitFactor]
    def __init__(self, scale_num: _Optional[float] = ..., scale_den: _Optional[float] = ..., factors: _Optional[_Iterable[_Union[UnitFactor, _Mapping]]] = ...) -> None: ...

class UnitFactor(_message.Message):
    __slots__ = ("unit_id", "exponent")
    UNIT_ID_FIELD_NUMBER: _ClassVar[int]
    EXPONENT_FIELD_NUMBER: _ClassVar[int]
    unit_id: str
    exponent: float
    def __init__(self, unit_id: _Optional[str] = ..., exponent: _Optional[float] = ...) -> None: ...

class Diagnostic(_message.Message):
    __slots__ = ("severity", "message", "span", "code", "order_dependent", "independent", "fixes")
    SEVERITY_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    SPAN_FIELD_NUMBER: _ClassVar[int]
    CODE_FIELD_NUMBER: _ClassVar[int]
    ORDER_DEPENDENT_FIELD_NUMBER: _ClassVar[int]
    INDEPENDENT_FIELD_NUMBER: _ClassVar[int]
    FIXES_FIELD_NUMBER: _ClassVar[int]
    severity: str
    message: str
    span: Span
    code: str
    order_dependent: _containers.RepeatedScalarFieldContainer[str]
    independent: bool
    fixes: _containers.RepeatedCompositeFieldContainer[DiagnosticFix]
    def __init__(self, severity: _Optional[str] = ..., message: _Optional[str] = ..., span: _Optional[_Union[Span, _Mapping]] = ..., code: _Optional[str] = ..., order_dependent: _Optional[_Iterable[str]] = ..., independent: _Optional[bool] = ..., fixes: _Optional[_Iterable[_Union[DiagnosticFix, _Mapping]]] = ...) -> None: ...

class DiagnosticFix(_message.Message):
    __slots__ = ("title", "preferred", "edits")
    TITLE_FIELD_NUMBER: _ClassVar[int]
    PREFERRED_FIELD_NUMBER: _ClassVar[int]
    EDITS_FIELD_NUMBER: _ClassVar[int]
    title: str
    preferred: bool
    edits: _containers.RepeatedCompositeFieldContainer[DiagnosticEdit]
    def __init__(self, title: _Optional[str] = ..., preferred: _Optional[bool] = ..., edits: _Optional[_Iterable[_Union[DiagnosticEdit, _Mapping]]] = ...) -> None: ...

class DiagnosticEdit(_message.Message):
    __slots__ = ("span", "new_text")
    SPAN_FIELD_NUMBER: _ClassVar[int]
    NEW_TEXT_FIELD_NUMBER: _ClassVar[int]
    span: Span
    new_text: str
    def __init__(self, span: _Optional[_Union[Span, _Mapping]] = ..., new_text: _Optional[str] = ...) -> None: ...

class Span(_message.Message):
    __slots__ = ("file", "start_line", "start_col", "end_line", "end_col")
    FILE_FIELD_NUMBER: _ClassVar[int]
    START_LINE_FIELD_NUMBER: _ClassVar[int]
    START_COL_FIELD_NUMBER: _ClassVar[int]
    END_LINE_FIELD_NUMBER: _ClassVar[int]
    END_COL_FIELD_NUMBER: _ClassVar[int]
    file: str
    start_line: int
    start_col: int
    end_line: int
    end_col: int
    def __init__(self, file: _Optional[str] = ..., start_line: _Optional[int] = ..., start_col: _Optional[int] = ..., end_line: _Optional[int] = ..., end_col: _Optional[int] = ...) -> None: ...

class ServerInfoRequest(_message.Message):
    __slots__ = ()
    def __init__(self) -> None: ...

class ServerInfoResponse(_message.Message):
    __slots__ = ("version", "capabilities", "user_library_configured")
    VERSION_FIELD_NUMBER: _ClassVar[int]
    CAPABILITIES_FIELD_NUMBER: _ClassVar[int]
    USER_LIBRARY_CONFIGURED_FIELD_NUMBER: _ClassVar[int]
    version: str
    capabilities: _containers.RepeatedScalarFieldContainer[str]
    user_library_configured: bool
    def __init__(self, version: _Optional[str] = ..., capabilities: _Optional[_Iterable[str]] = ..., user_library_configured: _Optional[bool] = ...) -> None: ...

class QueryRequest(_message.Message):
    __slots__ = ("model_hash", "query", "oslc_query", "as_view")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    QUERY_FIELD_NUMBER: _ClassVar[int]
    OSLC_QUERY_FIELD_NUMBER: _ClassVar[int]
    AS_VIEW_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    query: Query
    oslc_query: str
    as_view: bool
    def __init__(self, model_hash: _Optional[str] = ..., query: _Optional[_Union[Query, _Mapping]] = ..., oslc_query: _Optional[str] = ..., as_view: _Optional[bool] = ...) -> None: ...

class QueryResponse(_message.Message):
    __slots__ = ("elements", "result_view")
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    RESULT_VIEW_FIELD_NUMBER: _ClassVar[int]
    elements: _containers.RepeatedCompositeFieldContainer[QueryResultElement]
    result_view: str
    def __init__(self, elements: _Optional[_Iterable[_Union[QueryResultElement, _Mapping]]] = ..., result_view: _Optional[str] = ...) -> None: ...

class Query(_message.Message):
    __slots__ = ("scope", "select", "where", "order_by")
    SCOPE_FIELD_NUMBER: _ClassVar[int]
    SELECT_FIELD_NUMBER: _ClassVar[int]
    WHERE_FIELD_NUMBER: _ClassVar[int]
    ORDER_BY_FIELD_NUMBER: _ClassVar[int]
    scope: _containers.RepeatedScalarFieldContainer[str]
    select: _containers.RepeatedScalarFieldContainer[str]
    where: Constraint
    order_by: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, scope: _Optional[_Iterable[str]] = ..., select: _Optional[_Iterable[str]] = ..., where: _Optional[_Union[Constraint, _Mapping]] = ..., order_by: _Optional[_Iterable[str]] = ...) -> None: ...

class Constraint(_message.Message):
    __slots__ = ("primitive", "composite")
    PRIMITIVE_FIELD_NUMBER: _ClassVar[int]
    COMPOSITE_FIELD_NUMBER: _ClassVar[int]
    primitive: PrimitiveConstraint
    composite: CompositeConstraint
    def __init__(self, primitive: _Optional[_Union[PrimitiveConstraint, _Mapping]] = ..., composite: _Optional[_Union[CompositeConstraint, _Mapping]] = ...) -> None: ...

class PrimitiveConstraint(_message.Message):
    __slots__ = ("inverse", "property", "operator", "value")
    INVERSE_FIELD_NUMBER: _ClassVar[int]
    PROPERTY_FIELD_NUMBER: _ClassVar[int]
    OPERATOR_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    inverse: bool
    property: str
    operator: PrimitiveOperator
    value: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, inverse: _Optional[bool] = ..., property: _Optional[str] = ..., operator: _Optional[_Union[PrimitiveOperator, str]] = ..., value: _Optional[_Iterable[str]] = ...) -> None: ...

class CompositeConstraint(_message.Message):
    __slots__ = ("operator", "constraint")
    OPERATOR_FIELD_NUMBER: _ClassVar[int]
    CONSTRAINT_FIELD_NUMBER: _ClassVar[int]
    operator: CompositeOperator
    constraint: _containers.RepeatedCompositeFieldContainer[Constraint]
    def __init__(self, operator: _Optional[_Union[CompositeOperator, str]] = ..., constraint: _Optional[_Iterable[_Union[Constraint, _Mapping]]] = ...) -> None: ...

class QueryResultElement(_message.Message):
    __slots__ = ("id", "type", "properties", "path")
    class PropertiesEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: str
        def __init__(self, key: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...
    ID_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    PROPERTIES_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    id: str
    type: str
    properties: _containers.ScalarMap[str, str]
    path: str
    def __init__(self, id: _Optional[str] = ..., type: _Optional[str] = ..., properties: _Optional[_Mapping[str, str]] = ..., path: _Optional[str] = ...) -> None: ...

class SweepRange(_message.Message):
    __slots__ = ("parameter", "start", "end", "step")
    PARAMETER_FIELD_NUMBER: _ClassVar[int]
    START_FIELD_NUMBER: _ClassVar[int]
    END_FIELD_NUMBER: _ClassVar[int]
    STEP_FIELD_NUMBER: _ClassVar[int]
    parameter: str
    start: Value
    end: Value
    step: Value
    def __init__(self, parameter: _Optional[str] = ..., start: _Optional[_Union[Value, _Mapping]] = ..., end: _Optional[_Union[Value, _Mapping]] = ..., step: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...

class RunSweepRequest(_message.Message):
    __slots__ = ("model_hash", "symbol_id", "subject_symbol_id", "arguments", "named_arguments", "ranges", "samples", "seed", "engine")
    class NamedArgumentsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    NAMED_ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    RANGES_FIELD_NUMBER: _ClassVar[int]
    SAMPLES_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    symbol_id: str
    subject_symbol_id: str
    arguments: _containers.RepeatedCompositeFieldContainer[Value]
    named_arguments: _containers.MessageMap[str, Value]
    ranges: _containers.RepeatedCompositeFieldContainer[SweepRange]
    samples: int
    seed: int
    engine: str
    def __init__(self, model_hash: _Optional[str] = ..., symbol_id: _Optional[str] = ..., subject_symbol_id: _Optional[str] = ..., arguments: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., named_arguments: _Optional[_Mapping[str, Value]] = ..., ranges: _Optional[_Iterable[_Union[SweepRange, _Mapping]]] = ..., samples: _Optional[int] = ..., seed: _Optional[int] = ..., engine: _Optional[str] = ...) -> None: ...

class SweepRow(_message.Message):
    __slots__ = ("inputs", "outputs", "verdicts", "elapsed_micros", "error", "failure_reason", "evaluations")
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    VERDICTS_FIELD_NUMBER: _ClassVar[int]
    ELAPSED_MICROS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    EVALUATIONS_FIELD_NUMBER: _ClassVar[int]
    inputs: _containers.RepeatedCompositeFieldContainer[CalcOutput]
    outputs: _containers.RepeatedCompositeFieldContainer[CalcOutput]
    verdicts: _containers.RepeatedCompositeFieldContainer[Verdict]
    elapsed_micros: int
    error: str
    failure_reason: FailureReason
    evaluations: _containers.RepeatedCompositeFieldContainer[CaseEvaluation]
    def __init__(self, inputs: _Optional[_Iterable[_Union[CalcOutput, _Mapping]]] = ..., outputs: _Optional[_Iterable[_Union[CalcOutput, _Mapping]]] = ..., verdicts: _Optional[_Iterable[_Union[Verdict, _Mapping]]] = ..., elapsed_micros: _Optional[int] = ..., error: _Optional[str] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., evaluations: _Optional[_Iterable[_Union[CaseEvaluation, _Mapping]]] = ...) -> None: ...

class RunSweepResponse(_message.Message):
    __slots__ = ("rows", "parameters", "sampled", "seed", "error", "diagnostics", "failure_reason", "instances", "engine", "strength", "bounds")
    ROWS_FIELD_NUMBER: _ClassVar[int]
    PARAMETERS_FIELD_NUMBER: _ClassVar[int]
    SAMPLED_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    rows: _containers.RepeatedCompositeFieldContainer[SweepRow]
    parameters: _containers.RepeatedScalarFieldContainer[str]
    sampled: bool
    seed: int
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    failure_reason: FailureReason
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    engine: str
    strength: str
    bounds: _containers.RepeatedCompositeFieldContainer[Bound]
    def __init__(self, rows: _Optional[_Iterable[_Union[SweepRow, _Mapping]]] = ..., parameters: _Optional[_Iterable[str]] = ..., sampled: _Optional[bool] = ..., seed: _Optional[int] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., engine: _Optional[str] = ..., strength: _Optional[str] = ..., bounds: _Optional[_Iterable[_Union[Bound, _Mapping]]] = ...) -> None: ...

class RunRunsRequest(_message.Message):
    __slots__ = ("model_hash", "action_symbol_id", "analysis_symbol_id", "inputs", "performer_symbol_id", "subject_symbol_id", "arguments", "named_arguments", "runs", "seed", "draws", "clock_step", "observe", "engine")
    class InputsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    class NamedArgumentsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ACTION_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ANALYSIS_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    INPUTS_FIELD_NUMBER: _ClassVar[int]
    PERFORMER_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    NAMED_ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    DRAWS_FIELD_NUMBER: _ClassVar[int]
    CLOCK_STEP_FIELD_NUMBER: _ClassVar[int]
    OBSERVE_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    action_symbol_id: str
    analysis_symbol_id: str
    inputs: _containers.MessageMap[str, Value]
    performer_symbol_id: str
    subject_symbol_id: str
    arguments: _containers.RepeatedCompositeFieldContainer[Value]
    named_arguments: _containers.MessageMap[str, Value]
    runs: int
    seed: int
    draws: str
    clock_step: float
    observe: _containers.RepeatedScalarFieldContainer[str]
    engine: str
    def __init__(self, model_hash: _Optional[str] = ..., action_symbol_id: _Optional[str] = ..., analysis_symbol_id: _Optional[str] = ..., inputs: _Optional[_Mapping[str, Value]] = ..., performer_symbol_id: _Optional[str] = ..., subject_symbol_id: _Optional[str] = ..., arguments: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., named_arguments: _Optional[_Mapping[str, Value]] = ..., runs: _Optional[int] = ..., seed: _Optional[int] = ..., draws: _Optional[str] = ..., clock_step: _Optional[float] = ..., observe: _Optional[_Iterable[str]] = ..., engine: _Optional[str] = ...) -> None: ...

class RunDistribution(_message.Message):
    __slots__ = ("name", "unit", "count", "numeric", "min", "max", "mean", "deviation", "percentiles", "histogram", "values")
    NAME_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    NUMERIC_FIELD_NUMBER: _ClassVar[int]
    MIN_FIELD_NUMBER: _ClassVar[int]
    MAX_FIELD_NUMBER: _ClassVar[int]
    MEAN_FIELD_NUMBER: _ClassVar[int]
    DEVIATION_FIELD_NUMBER: _ClassVar[int]
    PERCENTILES_FIELD_NUMBER: _ClassVar[int]
    HISTOGRAM_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    name: str
    unit: str
    count: int
    numeric: bool
    min: Value
    max: Value
    mean: Value
    deviation: float
    percentiles: _containers.RepeatedCompositeFieldContainer[RunPercentile]
    histogram: _containers.RepeatedCompositeFieldContainer[RunHistogramBin]
    values: _containers.RepeatedCompositeFieldContainer[RunCountedValue]
    def __init__(self, name: _Optional[str] = ..., unit: _Optional[str] = ..., count: _Optional[int] = ..., numeric: _Optional[bool] = ..., min: _Optional[_Union[Value, _Mapping]] = ..., max: _Optional[_Union[Value, _Mapping]] = ..., mean: _Optional[_Union[Value, _Mapping]] = ..., deviation: _Optional[float] = ..., percentiles: _Optional[_Iterable[_Union[RunPercentile, _Mapping]]] = ..., histogram: _Optional[_Iterable[_Union[RunHistogramBin, _Mapping]]] = ..., values: _Optional[_Iterable[_Union[RunCountedValue, _Mapping]]] = ...) -> None: ...

class RunPercentile(_message.Message):
    __slots__ = ("percentile", "value")
    PERCENTILE_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    percentile: float
    value: Value
    def __init__(self, percentile: _Optional[float] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...

class RunHistogramBin(_message.Message):
    __slots__ = ("low", "high", "count")
    LOW_FIELD_NUMBER: _ClassVar[int]
    HIGH_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    low: Value
    high: Value
    count: int
    def __init__(self, low: _Optional[_Union[Value, _Mapping]] = ..., high: _Optional[_Union[Value, _Mapping]] = ..., count: _Optional[int] = ...) -> None: ...

class RunCountedValue(_message.Message):
    __slots__ = ("value", "count")
    VALUE_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    value: Value
    count: int
    def __init__(self, value: _Optional[_Union[Value, _Mapping]] = ..., count: _Optional[int] = ...) -> None: ...

class SelfCheckRequest(_message.Message):
    __slots__ = ("model_hash", "self_check_package")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SELF_CHECK_PACKAGE_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    self_check_package: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, model_hash: _Optional[str] = ..., self_check_package: _Optional[_Iterable[str]] = ...) -> None: ...

class SelfCheckFinding(_message.Message):
    __slots__ = ("status", "subject", "location", "constraint", "element", "message", "line")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    LOCATION_FIELD_NUMBER: _ClassVar[int]
    CONSTRAINT_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    MESSAGE_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    status: str
    subject: str
    location: str
    constraint: str
    element: str
    message: str
    line: str
    def __init__(self, status: _Optional[str] = ..., subject: _Optional[str] = ..., location: _Optional[str] = ..., constraint: _Optional[str] = ..., element: _Optional[str] = ..., message: _Optional[str] = ..., line: _Optional[str] = ...) -> None: ...

class SelfCheckApplication(_message.Message):
    __slots__ = ("constraint", "count")
    CONSTRAINT_FIELD_NUMBER: _ClassVar[int]
    COUNT_FIELD_NUMBER: _ClassVar[int]
    constraint: str
    count: int
    def __init__(self, constraint: _Optional[str] = ..., count: _Optional[int] = ...) -> None: ...

class SelfCheckResponse(_message.Message):
    __slots__ = ("status", "findings", "elements", "checks", "violations", "unevaluated", "evaluation_errors", "applications", "summary", "error", "diagnostics")
    STATUS_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    CHECKS_FIELD_NUMBER: _ClassVar[int]
    VIOLATIONS_FIELD_NUMBER: _ClassVar[int]
    UNEVALUATED_FIELD_NUMBER: _ClassVar[int]
    EVALUATION_ERRORS_FIELD_NUMBER: _ClassVar[int]
    APPLICATIONS_FIELD_NUMBER: _ClassVar[int]
    SUMMARY_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    status: str
    findings: _containers.RepeatedCompositeFieldContainer[SelfCheckFinding]
    elements: int
    checks: int
    violations: int
    unevaluated: int
    evaluation_errors: int
    applications: _containers.RepeatedCompositeFieldContainer[SelfCheckApplication]
    summary: str
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, status: _Optional[str] = ..., findings: _Optional[_Iterable[_Union[SelfCheckFinding, _Mapping]]] = ..., elements: _Optional[int] = ..., checks: _Optional[int] = ..., violations: _Optional[int] = ..., unevaluated: _Optional[int] = ..., evaluation_errors: _Optional[int] = ..., applications: _Optional[_Iterable[_Union[SelfCheckApplication, _Mapping]]] = ..., summary: _Optional[str] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class RecordRunRequest(_message.Message):
    __slots__ = ("model_hash", "analysis_symbol_id", "subject_symbol_id", "arguments", "named_arguments", "engine", "record_into", "ranges", "runs", "seed", "accept_documents")
    class NamedArgumentsEntry(_message.Message):
        __slots__ = ("key", "value")
        KEY_FIELD_NUMBER: _ClassVar[int]
        VALUE_FIELD_NUMBER: _ClassVar[int]
        key: str
        value: Value
        def __init__(self, key: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ...) -> None: ...
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ANALYSIS_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_SYMBOL_ID_FIELD_NUMBER: _ClassVar[int]
    ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    NAMED_ARGUMENTS_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    RECORD_INTO_FIELD_NUMBER: _ClassVar[int]
    RANGES_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    analysis_symbol_id: str
    subject_symbol_id: str
    arguments: _containers.RepeatedCompositeFieldContainer[Value]
    named_arguments: _containers.MessageMap[str, Value]
    engine: str
    record_into: str
    ranges: _containers.RepeatedCompositeFieldContainer[SweepRange]
    runs: int
    seed: int
    accept_documents: bool
    def __init__(self, model_hash: _Optional[str] = ..., analysis_symbol_id: _Optional[str] = ..., subject_symbol_id: _Optional[str] = ..., arguments: _Optional[_Iterable[_Union[Value, _Mapping]]] = ..., named_arguments: _Optional[_Mapping[str, Value]] = ..., engine: _Optional[str] = ..., record_into: _Optional[str] = ..., ranges: _Optional[_Iterable[_Union[SweepRange, _Mapping]]] = ..., runs: _Optional[int] = ..., seed: _Optional[int] = ..., accept_documents: _Optional[bool] = ...) -> None: ...

class RecordRunResponse(_message.Message):
    __slots__ = ("run", "sweep", "sample", "package", "definition", "records", "source", "content", "documents", "skipped", "reasons", "error", "failure_reason", "diagnostics", "model_hash")
    RUN_FIELD_NUMBER: _ClassVar[int]
    SWEEP_FIELD_NUMBER: _ClassVar[int]
    SAMPLE_FIELD_NUMBER: _ClassVar[int]
    PACKAGE_FIELD_NUMBER: _ClassVar[int]
    DEFINITION_FIELD_NUMBER: _ClassVar[int]
    RECORDS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    SKIPPED_FIELD_NUMBER: _ClassVar[int]
    REASONS_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    run: RunAnalysisResponse
    sweep: RunSweepResponse
    sample: RunRunsResponse
    package: str
    definition: str
    records: _containers.RepeatedScalarFieldContainer[str]
    source: str
    content: str
    documents: _containers.RepeatedCompositeFieldContainer[EditedDocument]
    skipped: int
    reasons: _containers.RepeatedScalarFieldContainer[str]
    error: str
    failure_reason: FailureReason
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    model_hash: str
    def __init__(self, run: _Optional[_Union[RunAnalysisResponse, _Mapping]] = ..., sweep: _Optional[_Union[RunSweepResponse, _Mapping]] = ..., sample: _Optional[_Union[RunRunsResponse, _Mapping]] = ..., package: _Optional[str] = ..., definition: _Optional[str] = ..., records: _Optional[_Iterable[str]] = ..., source: _Optional[str] = ..., content: _Optional[str] = ..., documents: _Optional[_Iterable[_Union[EditedDocument, _Mapping]]] = ..., skipped: _Optional[int] = ..., reasons: _Optional[_Iterable[str]] = ..., error: _Optional[str] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., model_hash: _Optional[str] = ...) -> None: ...

class RunRunsResponse(_message.Message):
    __slots__ = ("rows", "observables", "distributions", "lines", "outputs", "verdicts", "unconcluded", "error", "diagnostics", "failure_reason", "instances", "engine", "strength", "bounds", "seed")
    ROWS_FIELD_NUMBER: _ClassVar[int]
    OBSERVABLES_FIELD_NUMBER: _ClassVar[int]
    DISTRIBUTIONS_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    OUTPUTS_FIELD_NUMBER: _ClassVar[int]
    VERDICTS_FIELD_NUMBER: _ClassVar[int]
    UNCONCLUDED_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    rows: _containers.RepeatedCompositeFieldContainer[SweepRow]
    observables: _containers.RepeatedScalarFieldContainer[str]
    distributions: _containers.RepeatedCompositeFieldContainer[RunDistribution]
    lines: _containers.RepeatedScalarFieldContainer[str]
    outputs: _containers.RepeatedCompositeFieldContainer[CalcOutput]
    verdicts: _containers.RepeatedCompositeFieldContainer[Verdict]
    unconcluded: str
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    failure_reason: FailureReason
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    engine: str
    strength: str
    bounds: _containers.RepeatedCompositeFieldContainer[Bound]
    seed: int
    def __init__(self, rows: _Optional[_Iterable[_Union[SweepRow, _Mapping]]] = ..., observables: _Optional[_Iterable[str]] = ..., distributions: _Optional[_Iterable[_Union[RunDistribution, _Mapping]]] = ..., lines: _Optional[_Iterable[str]] = ..., outputs: _Optional[_Iterable[_Union[CalcOutput, _Mapping]]] = ..., verdicts: _Optional[_Iterable[_Union[Verdict, _Mapping]]] = ..., unconcluded: _Optional[str] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., engine: _Optional[str] = ..., strength: _Optional[str] = ..., bounds: _Optional[_Iterable[_Union[Bound, _Mapping]]] = ..., seed: _Optional[int] = ...) -> None: ...

class RunDocumentQueryRequest(_message.Message):
    __slots__ = ("model_hash", "query_id", "bindings", "inline_query", "as_view")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    QUERY_ID_FIELD_NUMBER: _ClassVar[int]
    BINDINGS_FIELD_NUMBER: _ClassVar[int]
    INLINE_QUERY_FIELD_NUMBER: _ClassVar[int]
    AS_VIEW_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    query_id: str
    bindings: _containers.RepeatedCompositeFieldContainer[DocumentQueryBinding]
    inline_query: str
    as_view: bool
    def __init__(self, model_hash: _Optional[str] = ..., query_id: _Optional[str] = ..., bindings: _Optional[_Iterable[_Union[DocumentQueryBinding, _Mapping]]] = ..., inline_query: _Optional[str] = ..., as_view: _Optional[bool] = ...) -> None: ...

class DocumentQueryBinding(_message.Message):
    __slots__ = ("parameter", "values")
    PARAMETER_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    parameter: str
    values: _containers.RepeatedCompositeFieldContainer[DocumentValue]
    def __init__(self, parameter: _Optional[str] = ..., values: _Optional[_Iterable[_Union[DocumentValue, _Mapping]]] = ...) -> None: ...

class DocumentValue(_message.Message):
    __slots__ = ("element_id", "string_value", "int_value", "real_value", "bool_value", "infinity", "quantity", "verdict", "object", "state", "event", "big_int_value", "rational_value", "element_type")
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    STRING_VALUE_FIELD_NUMBER: _ClassVar[int]
    INT_VALUE_FIELD_NUMBER: _ClassVar[int]
    REAL_VALUE_FIELD_NUMBER: _ClassVar[int]
    BOOL_VALUE_FIELD_NUMBER: _ClassVar[int]
    INFINITY_FIELD_NUMBER: _ClassVar[int]
    QUANTITY_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    OBJECT_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    EVENT_FIELD_NUMBER: _ClassVar[int]
    BIG_INT_VALUE_FIELD_NUMBER: _ClassVar[int]
    RATIONAL_VALUE_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_TYPE_FIELD_NUMBER: _ClassVar[int]
    element_id: str
    string_value: str
    int_value: int
    real_value: float
    bool_value: bool
    infinity: bool
    quantity: Quantity
    verdict: DocumentVerdict
    object: DocumentObject
    state: DocumentState
    event: DocumentEvent
    big_int_value: str
    rational_value: Rational
    element_type: str
    def __init__(self, element_id: _Optional[str] = ..., string_value: _Optional[str] = ..., int_value: _Optional[int] = ..., real_value: _Optional[float] = ..., bool_value: _Optional[bool] = ..., infinity: _Optional[bool] = ..., quantity: _Optional[_Union[Quantity, _Mapping]] = ..., verdict: _Optional[_Union[DocumentVerdict, _Mapping]] = ..., object: _Optional[_Union[DocumentObject, _Mapping]] = ..., state: _Optional[_Union[DocumentState, _Mapping]] = ..., event: _Optional[_Union[DocumentEvent, _Mapping]] = ..., big_int_value: _Optional[str] = ..., rational_value: _Optional[_Union[Rational, _Mapping]] = ..., element_type: _Optional[str] = ...) -> None: ...

class DocumentObject(_message.Message):
    __slots__ = ("instance_id", "path", "element", "generation")
    INSTANCE_ID_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    GENERATION_FIELD_NUMBER: _ClassVar[int]
    instance_id: int
    path: str
    element: DocumentValue
    generation: int
    def __init__(self, instance_id: _Optional[int] = ..., path: _Optional[str] = ..., element: _Optional[_Union[DocumentValue, _Mapping]] = ..., generation: _Optional[int] = ...) -> None: ...

class DocumentVerdict(_message.Message):
    __slots__ = ("assertion", "kind", "text", "path", "verdict", "condition", "reason", "verification")
    ASSERTION_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    PATH_FIELD_NUMBER: _ClassVar[int]
    VERDICT_FIELD_NUMBER: _ClassVar[int]
    CONDITION_FIELD_NUMBER: _ClassVar[int]
    REASON_FIELD_NUMBER: _ClassVar[int]
    VERIFICATION_FIELD_NUMBER: _ClassVar[int]
    assertion: DocumentValue
    kind: str
    text: str
    path: str
    verdict: str
    condition: str
    reason: str
    verification: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, assertion: _Optional[_Union[DocumentValue, _Mapping]] = ..., kind: _Optional[str] = ..., text: _Optional[str] = ..., path: _Optional[str] = ..., verdict: _Optional[str] = ..., condition: _Optional[str] = ..., reason: _Optional[str] = ..., verification: _Optional[_Iterable[str]] = ...) -> None: ...

class DocumentState(_message.Message):
    __slots__ = ("object", "machine", "name", "state_path", "state", "region", "enclosing")
    OBJECT_FIELD_NUMBER: _ClassVar[int]
    MACHINE_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    STATE_PATH_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    REGION_FIELD_NUMBER: _ClassVar[int]
    ENCLOSING_FIELD_NUMBER: _ClassVar[int]
    object: DocumentObject
    machine: str
    name: str
    state_path: str
    state: DocumentValue
    region: str
    enclosing: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, object: _Optional[_Union[DocumentObject, _Mapping]] = ..., machine: _Optional[str] = ..., name: _Optional[str] = ..., state_path: _Optional[str] = ..., state: _Optional[_Union[DocumentValue, _Mapping]] = ..., region: _Optional[str] = ..., enclosing: _Optional[_Iterable[str]] = ...) -> None: ...

class DocumentEvent(_message.Message):
    __slots__ = ("kind", "time", "object", "machine", "state", "to", "target", "event", "payload", "alternatives", "taken", "text", "token", "step", "feature", "value")
    KIND_FIELD_NUMBER: _ClassVar[int]
    TIME_FIELD_NUMBER: _ClassVar[int]
    OBJECT_FIELD_NUMBER: _ClassVar[int]
    MACHINE_FIELD_NUMBER: _ClassVar[int]
    STATE_FIELD_NUMBER: _ClassVar[int]
    FROM_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    EVENT_FIELD_NUMBER: _ClassVar[int]
    PAYLOAD_FIELD_NUMBER: _ClassVar[int]
    ALTERNATIVES_FIELD_NUMBER: _ClassVar[int]
    TAKEN_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    TOKEN_FIELD_NUMBER: _ClassVar[int]
    STEP_FIELD_NUMBER: _ClassVar[int]
    FEATURE_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    kind: str
    time: DocumentValue
    object: DocumentObject
    machine: str
    state: str
    to: str
    target: DocumentObject
    event: str
    payload: _containers.RepeatedScalarFieldContainer[str]
    alternatives: _containers.RepeatedScalarFieldContainer[str]
    taken: str
    text: str
    token: int
    step: int
    feature: str
    value: Value
    def __init__(self, kind: _Optional[str] = ..., time: _Optional[_Union[DocumentValue, _Mapping]] = ..., object: _Optional[_Union[DocumentObject, _Mapping]] = ..., machine: _Optional[str] = ..., state: _Optional[str] = ..., to: _Optional[str] = ..., target: _Optional[_Union[DocumentObject, _Mapping]] = ..., event: _Optional[str] = ..., payload: _Optional[_Iterable[str]] = ..., alternatives: _Optional[_Iterable[str]] = ..., taken: _Optional[str] = ..., text: _Optional[str] = ..., token: _Optional[int] = ..., step: _Optional[int] = ..., feature: _Optional[str] = ..., value: _Optional[_Union[Value, _Mapping]] = ..., **kwargs) -> None: ...

class DocumentQueryColumn(_message.Message):
    __slots__ = ("name",)
    NAME_FIELD_NUMBER: _ClassVar[int]
    name: str
    def __init__(self, name: _Optional[str] = ...) -> None: ...

class DocumentQueryCell(_message.Message):
    __slots__ = ("values",)
    VALUES_FIELD_NUMBER: _ClassVar[int]
    values: _containers.RepeatedCompositeFieldContainer[DocumentValue]
    def __init__(self, values: _Optional[_Iterable[_Union[DocumentValue, _Mapping]]] = ...) -> None: ...

class DocumentQueryRow(_message.Message):
    __slots__ = ("element", "cells")
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    CELLS_FIELD_NUMBER: _ClassVar[int]
    element: DocumentValue
    cells: _containers.RepeatedCompositeFieldContainer[DocumentQueryCell]
    def __init__(self, element: _Optional[_Union[DocumentValue, _Mapping]] = ..., cells: _Optional[_Iterable[_Union[DocumentQueryCell, _Mapping]]] = ...) -> None: ...

class RunDocumentQueryResponse(_message.Message):
    __slots__ = ("columns", "rows", "result_view")
    COLUMNS_FIELD_NUMBER: _ClassVar[int]
    ROWS_FIELD_NUMBER: _ClassVar[int]
    RESULT_VIEW_FIELD_NUMBER: _ClassVar[int]
    columns: _containers.RepeatedCompositeFieldContainer[DocumentQueryColumn]
    rows: _containers.RepeatedCompositeFieldContainer[DocumentQueryRow]
    result_view: str
    def __init__(self, columns: _Optional[_Iterable[_Union[DocumentQueryColumn, _Mapping]]] = ..., rows: _Optional[_Iterable[_Union[DocumentQueryRow, _Mapping]]] = ..., result_view: _Optional[str] = ...) -> None: ...

class QueryResultView(_message.Message):
    __slots__ = ("text",)
    TEXT_FIELD_NUMBER: _ClassVar[int]
    text: str
    def __init__(self, text: _Optional[str] = ...) -> None: ...

class QueryOutcome(_message.Message):
    __slots__ = ("kind", "step", "failures", "findings", "path_failures", "failures_total", "findings_total", "path_failures_total")
    KIND_FIELD_NUMBER: _ClassVar[int]
    STEP_FIELD_NUMBER: _ClassVar[int]
    FAILURES_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    PATH_FAILURES_FIELD_NUMBER: _ClassVar[int]
    FAILURES_TOTAL_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_TOTAL_FIELD_NUMBER: _ClassVar[int]
    PATH_FAILURES_TOTAL_FIELD_NUMBER: _ClassVar[int]
    kind: str
    step: str
    failures: _containers.RepeatedCompositeFieldContainer[QueryFailure]
    findings: _containers.RepeatedCompositeFieldContainer[QueryFinding]
    path_failures: _containers.RepeatedCompositeFieldContainer[QueryFailure]
    failures_total: int
    findings_total: int
    path_failures_total: int
    def __init__(self, kind: _Optional[str] = ..., step: _Optional[str] = ..., failures: _Optional[_Iterable[_Union[QueryFailure, _Mapping]]] = ..., findings: _Optional[_Iterable[_Union[QueryFinding, _Mapping]]] = ..., path_failures: _Optional[_Iterable[_Union[QueryFailure, _Mapping]]] = ..., failures_total: _Optional[int] = ..., findings_total: _Optional[int] = ..., path_failures_total: _Optional[int] = ...) -> None: ...

class QueryFailure(_message.Message):
    __slots__ = ("step", "expected", "frontier")
    STEP_FIELD_NUMBER: _ClassVar[int]
    EXPECTED_FIELD_NUMBER: _ClassVar[int]
    FRONTIER_FIELD_NUMBER: _ClassVar[int]
    step: str
    expected: str
    frontier: QueryFrontier
    def __init__(self, step: _Optional[str] = ..., expected: _Optional[str] = ..., frontier: _Optional[_Union[QueryFrontier, _Mapping]] = ...) -> None: ...

class QueryFrontier(_message.Message):
    __slots__ = ("at", "members", "features", "kinds", "nearest", "members_total", "features_total", "kinds_total")
    AT_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_FIELD_NUMBER: _ClassVar[int]
    FEATURES_FIELD_NUMBER: _ClassVar[int]
    KINDS_FIELD_NUMBER: _ClassVar[int]
    NEAREST_FIELD_NUMBER: _ClassVar[int]
    MEMBERS_TOTAL_FIELD_NUMBER: _ClassVar[int]
    FEATURES_TOTAL_FIELD_NUMBER: _ClassVar[int]
    KINDS_TOTAL_FIELD_NUMBER: _ClassVar[int]
    at: str
    members: _containers.RepeatedCompositeFieldContainer[QueryFrontierMember]
    features: _containers.RepeatedCompositeFieldContainer[QueryFrontierFeature]
    kinds: _containers.RepeatedScalarFieldContainer[str]
    nearest: str
    members_total: int
    features_total: int
    kinds_total: int
    def __init__(self, at: _Optional[str] = ..., members: _Optional[_Iterable[_Union[QueryFrontierMember, _Mapping]]] = ..., features: _Optional[_Iterable[_Union[QueryFrontierFeature, _Mapping]]] = ..., kinds: _Optional[_Iterable[str]] = ..., nearest: _Optional[str] = ..., members_total: _Optional[int] = ..., features_total: _Optional[int] = ..., kinds_total: _Optional[int] = ...) -> None: ...

class QueryFrontierMember(_message.Message):
    __slots__ = ("name", "metaclass")
    NAME_FIELD_NUMBER: _ClassVar[int]
    METACLASS_FIELD_NUMBER: _ClassVar[int]
    name: str
    metaclass: str
    def __init__(self, name: _Optional[str] = ..., metaclass: _Optional[str] = ...) -> None: ...

class QueryFrontierFeature(_message.Message):
    __slots__ = ("name", "type")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    name: str
    type: str
    def __init__(self, name: _Optional[str] = ..., type: _Optional[str] = ...) -> None: ...

class QueryFinding(_message.Message):
    __slots__ = ("step", "element", "constraint", "observed")
    STEP_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    CONSTRAINT_FIELD_NUMBER: _ClassVar[int]
    OBSERVED_FIELD_NUMBER: _ClassVar[int]
    step: str
    element: str
    constraint: str
    observed: str
    def __init__(self, step: _Optional[str] = ..., element: _Optional[str] = ..., constraint: _Optional[str] = ..., observed: _Optional[str] = ...) -> None: ...

class RenderDocumentRequest(_message.Message):
    __slots__ = ("model_hash", "document_id", "form")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_ID_FIELD_NUMBER: _ClassVar[int]
    FORM_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    document_id: str
    form: str
    def __init__(self, model_hash: _Optional[str] = ..., document_id: _Optional[str] = ..., form: _Optional[str] = ...) -> None: ...

class RenderDocumentResponse(_message.Message):
    __slots__ = ("markdown", "html", "asciidoc", "file_name")
    MARKDOWN_FIELD_NUMBER: _ClassVar[int]
    HTML_FIELD_NUMBER: _ClassVar[int]
    ASCIIDOC_FIELD_NUMBER: _ClassVar[int]
    FILE_NAME_FIELD_NUMBER: _ClassVar[int]
    markdown: str
    html: str
    asciidoc: str
    file_name: str
    def __init__(self, markdown: _Optional[str] = ..., html: _Optional[str] = ..., asciidoc: _Optional[str] = ..., file_name: _Optional[str] = ...) -> None: ...

class RenderViewRequest(_message.Message):
    __slots__ = ("model_hash", "view", "ports", "show", "depth", "compartments", "form", "palette", "style", "lines", "direction", "link", "unplaced", "roles")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    VIEW_FIELD_NUMBER: _ClassVar[int]
    PORTS_FIELD_NUMBER: _ClassVar[int]
    SHOW_FIELD_NUMBER: _ClassVar[int]
    DEPTH_FIELD_NUMBER: _ClassVar[int]
    COMPARTMENTS_FIELD_NUMBER: _ClassVar[int]
    FORM_FIELD_NUMBER: _ClassVar[int]
    PALETTE_FIELD_NUMBER: _ClassVar[int]
    STYLE_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    LINK_FIELD_NUMBER: _ClassVar[int]
    UNPLACED_FIELD_NUMBER: _ClassVar[int]
    ROLES_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    view: str
    ports: str
    show: _containers.RepeatedScalarFieldContainer[str]
    depth: int
    compartments: str
    form: str
    palette: str
    style: str
    lines: str
    direction: str
    link: str
    unplaced: str
    roles: str
    def __init__(self, model_hash: _Optional[str] = ..., view: _Optional[str] = ..., ports: _Optional[str] = ..., show: _Optional[_Iterable[str]] = ..., depth: _Optional[int] = ..., compartments: _Optional[str] = ..., form: _Optional[str] = ..., palette: _Optional[str] = ..., style: _Optional[str] = ..., lines: _Optional[str] = ..., direction: _Optional[str] = ..., link: _Optional[str] = ..., unplaced: _Optional[str] = ..., roles: _Optional[str] = ...) -> None: ...

class RenderViewResponse(_message.Message):
    __slots__ = ("view", "kind", "stated", "nodes", "edges", "columns", "rows", "canvas", "notes", "notices", "shown", "frame", "text", "header")
    VIEW_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    STATED_FIELD_NUMBER: _ClassVar[int]
    NODES_FIELD_NUMBER: _ClassVar[int]
    EDGES_FIELD_NUMBER: _ClassVar[int]
    COLUMNS_FIELD_NUMBER: _ClassVar[int]
    ROWS_FIELD_NUMBER: _ClassVar[int]
    CANVAS_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    NOTICES_FIELD_NUMBER: _ClassVar[int]
    SHOWN_FIELD_NUMBER: _ClassVar[int]
    FRAME_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    HEADER_FIELD_NUMBER: _ClassVar[int]
    view: str
    kind: str
    stated: str
    nodes: _containers.RepeatedCompositeFieldContainer[RenderNode]
    edges: _containers.RepeatedCompositeFieldContainer[RenderEdge]
    columns: _containers.RepeatedScalarFieldContainer[str]
    rows: _containers.RepeatedCompositeFieldContainer[RenderRow]
    canvas: RenderCanvas
    notes: _containers.RepeatedCompositeFieldContainer[RenderNote]
    notices: _containers.RepeatedScalarFieldContainer[str]
    shown: _containers.RepeatedScalarFieldContainer[str]
    frame: RenderFrame
    text: str
    header: _containers.RepeatedCompositeFieldContainer[RenderHeaderField]
    def __init__(self, view: _Optional[str] = ..., kind: _Optional[str] = ..., stated: _Optional[str] = ..., nodes: _Optional[_Iterable[_Union[RenderNode, _Mapping]]] = ..., edges: _Optional[_Iterable[_Union[RenderEdge, _Mapping]]] = ..., columns: _Optional[_Iterable[str]] = ..., rows: _Optional[_Iterable[_Union[RenderRow, _Mapping]]] = ..., canvas: _Optional[_Union[RenderCanvas, _Mapping]] = ..., notes: _Optional[_Iterable[_Union[RenderNote, _Mapping]]] = ..., notices: _Optional[_Iterable[str]] = ..., shown: _Optional[_Iterable[str]] = ..., frame: _Optional[_Union[RenderFrame, _Mapping]] = ..., text: _Optional[str] = ..., header: _Optional[_Iterable[_Union[RenderHeaderField, _Mapping]]] = ...) -> None: ...

class RenderHeaderField(_message.Message):
    __slots__ = ("name", "value")
    NAME_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    name: str
    value: str
    def __init__(self, name: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class RenderFrame(_message.Message):
    __slots__ = ("name", "type", "exposes", "filters", "annotations")
    NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    EXPOSES_FIELD_NUMBER: _ClassVar[int]
    FILTERS_FIELD_NUMBER: _ClassVar[int]
    ANNOTATIONS_FIELD_NUMBER: _ClassVar[int]
    name: str
    type: str
    exposes: _containers.RepeatedScalarFieldContainer[str]
    filters: _containers.RepeatedScalarFieldContainer[str]
    annotations: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, name: _Optional[str] = ..., type: _Optional[str] = ..., exposes: _Optional[_Iterable[str]] = ..., filters: _Optional[_Iterable[str]] = ..., annotations: _Optional[_Iterable[str]] = ...) -> None: ...

class RenderNode(_message.Message):
    __slots__ = ("id", "kind", "name", "name_synthesized", "type", "detail", "text", "stand_in", "parent", "ports", "origin", "geometry", "style", "compartment", "inherited", "arrow", "parallel", "element_id", "shape")
    ID_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    NAME_SYNTHESIZED_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    DETAIL_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    STAND_IN_FIELD_NUMBER: _ClassVar[int]
    PARENT_FIELD_NUMBER: _ClassVar[int]
    PORTS_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    GEOMETRY_FIELD_NUMBER: _ClassVar[int]
    STYLE_FIELD_NUMBER: _ClassVar[int]
    COMPARTMENT_FIELD_NUMBER: _ClassVar[int]
    INHERITED_FIELD_NUMBER: _ClassVar[int]
    ARROW_FIELD_NUMBER: _ClassVar[int]
    PARALLEL_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    SHAPE_FIELD_NUMBER: _ClassVar[int]
    id: str
    kind: str
    name: str
    name_synthesized: bool
    type: str
    detail: str
    text: str
    stand_in: bool
    parent: str
    ports: _containers.RepeatedCompositeFieldContainer[RenderPort]
    origin: Span
    geometry: RenderGeometry
    style: RenderStyle
    compartment: str
    inherited: bool
    arrow: str
    parallel: bool
    element_id: str
    shape: str
    def __init__(self, id: _Optional[str] = ..., kind: _Optional[str] = ..., name: _Optional[str] = ..., name_synthesized: _Optional[bool] = ..., type: _Optional[str] = ..., detail: _Optional[str] = ..., text: _Optional[str] = ..., stand_in: _Optional[bool] = ..., parent: _Optional[str] = ..., ports: _Optional[_Iterable[_Union[RenderPort, _Mapping]]] = ..., origin: _Optional[_Union[Span, _Mapping]] = ..., geometry: _Optional[_Union[RenderGeometry, _Mapping]] = ..., style: _Optional[_Union[RenderStyle, _Mapping]] = ..., compartment: _Optional[str] = ..., inherited: _Optional[bool] = ..., arrow: _Optional[str] = ..., parallel: _Optional[bool] = ..., element_id: _Optional[str] = ..., shape: _Optional[str] = ...) -> None: ...

class RenderPort(_message.Message):
    __slots__ = ("id", "name", "type", "direction", "inherited", "element_id")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    TYPE_FIELD_NUMBER: _ClassVar[int]
    DIRECTION_FIELD_NUMBER: _ClassVar[int]
    INHERITED_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    type: str
    direction: str
    inherited: bool
    element_id: str
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., type: _Optional[str] = ..., direction: _Optional[str] = ..., inherited: _Optional[bool] = ..., element_id: _Optional[str] = ...) -> None: ...

class RenderEdge(_message.Message):
    __slots__ = ("to", "from_port", "to_port", "label", "name", "kind", "origin", "route", "style", "element_id")
    FROM_FIELD_NUMBER: _ClassVar[int]
    TO_FIELD_NUMBER: _ClassVar[int]
    FROM_PORT_FIELD_NUMBER: _ClassVar[int]
    TO_PORT_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    KIND_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    ROUTE_FIELD_NUMBER: _ClassVar[int]
    STYLE_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    to: str
    from_port: str
    to_port: str
    label: str
    name: str
    kind: str
    origin: Span
    route: _containers.RepeatedCompositeFieldContainer[RenderPoint]
    style: RenderStyle
    element_id: str
    def __init__(self, to: _Optional[str] = ..., from_port: _Optional[str] = ..., to_port: _Optional[str] = ..., label: _Optional[str] = ..., name: _Optional[str] = ..., kind: _Optional[str] = ..., origin: _Optional[_Union[Span, _Mapping]] = ..., route: _Optional[_Iterable[_Union[RenderPoint, _Mapping]]] = ..., style: _Optional[_Union[RenderStyle, _Mapping]] = ..., element_id: _Optional[str] = ..., **kwargs) -> None: ...

class RenderGeometry(_message.Message):
    __slots__ = ("x", "y", "width", "height", "has_size", "collapsed", "unplaced", "keyword_hidden")
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    HAS_SIZE_FIELD_NUMBER: _ClassVar[int]
    COLLAPSED_FIELD_NUMBER: _ClassVar[int]
    UNPLACED_FIELD_NUMBER: _ClassVar[int]
    KEYWORD_HIDDEN_FIELD_NUMBER: _ClassVar[int]
    x: float
    y: float
    width: float
    height: float
    has_size: bool
    collapsed: bool
    unplaced: bool
    keyword_hidden: bool
    def __init__(self, x: _Optional[float] = ..., y: _Optional[float] = ..., width: _Optional[float] = ..., height: _Optional[float] = ..., has_size: _Optional[bool] = ..., collapsed: _Optional[bool] = ..., unplaced: _Optional[bool] = ..., keyword_hidden: _Optional[bool] = ...) -> None: ...

class RenderCanvas(_message.Message):
    __slots__ = ("unit", "width", "height", "has_size")
    UNIT_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    HAS_SIZE_FIELD_NUMBER: _ClassVar[int]
    unit: str
    width: float
    height: float
    has_size: bool
    def __init__(self, unit: _Optional[str] = ..., width: _Optional[float] = ..., height: _Optional[float] = ..., has_size: _Optional[bool] = ...) -> None: ...

class RenderStyle(_message.Message):
    __slots__ = ("fill", "line", "text", "font", "font_size", "bold", "italic", "line_width")
    FILL_FIELD_NUMBER: _ClassVar[int]
    LINE_FIELD_NUMBER: _ClassVar[int]
    TEXT_FIELD_NUMBER: _ClassVar[int]
    FONT_FIELD_NUMBER: _ClassVar[int]
    FONT_SIZE_FIELD_NUMBER: _ClassVar[int]
    BOLD_FIELD_NUMBER: _ClassVar[int]
    ITALIC_FIELD_NUMBER: _ClassVar[int]
    LINE_WIDTH_FIELD_NUMBER: _ClassVar[int]
    fill: str
    line: str
    text: str
    font: str
    font_size: float
    bold: bool
    italic: bool
    line_width: float
    def __init__(self, fill: _Optional[str] = ..., line: _Optional[str] = ..., text: _Optional[str] = ..., font: _Optional[str] = ..., font_size: _Optional[float] = ..., bold: _Optional[bool] = ..., italic: _Optional[bool] = ..., line_width: _Optional[float] = ...) -> None: ...

class RenderPoint(_message.Message):
    __slots__ = ("x", "y")
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    x: float
    y: float
    def __init__(self, x: _Optional[float] = ..., y: _Optional[float] = ...) -> None: ...

class RenderRow(_message.Message):
    __slots__ = ("cells", "origin")
    CELLS_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    cells: _containers.RepeatedScalarFieldContainer[str]
    origin: Span
    def __init__(self, cells: _Optional[_Iterable[str]] = ..., origin: _Optional[_Union[Span, _Mapping]] = ...) -> None: ...

class RenderNote(_message.Message):
    __slots__ = ("text", "anchor", "edge_from", "edge_to", "x", "y", "width", "height", "has_size", "origin")
    TEXT_FIELD_NUMBER: _ClassVar[int]
    ANCHOR_FIELD_NUMBER: _ClassVar[int]
    EDGE_FROM_FIELD_NUMBER: _ClassVar[int]
    EDGE_TO_FIELD_NUMBER: _ClassVar[int]
    X_FIELD_NUMBER: _ClassVar[int]
    Y_FIELD_NUMBER: _ClassVar[int]
    WIDTH_FIELD_NUMBER: _ClassVar[int]
    HEIGHT_FIELD_NUMBER: _ClassVar[int]
    HAS_SIZE_FIELD_NUMBER: _ClassVar[int]
    ORIGIN_FIELD_NUMBER: _ClassVar[int]
    text: str
    anchor: str
    edge_from: str
    edge_to: str
    x: float
    y: float
    width: float
    height: float
    has_size: bool
    origin: Span
    def __init__(self, text: _Optional[str] = ..., anchor: _Optional[str] = ..., edge_from: _Optional[str] = ..., edge_to: _Optional[str] = ..., x: _Optional[float] = ..., y: _Optional[float] = ..., width: _Optional[float] = ..., height: _Optional[float] = ..., has_size: _Optional[bool] = ..., origin: _Optional[_Union[Span, _Mapping]] = ...) -> None: ...

class ExportGraphsRequest(_message.Message):
    __slots__ = ("model_hash", "subject")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    subject: str
    def __init__(self, model_hash: _Optional[str] = ..., subject: _Optional[str] = ...) -> None: ...

class ExportGraphsResponse(_message.Message):
    __slots__ = ("content", "version", "subject")
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    VERSION_FIELD_NUMBER: _ClassVar[int]
    SUBJECT_FIELD_NUMBER: _ClassVar[int]
    content: str
    version: int
    subject: str
    def __init__(self, content: _Optional[str] = ..., version: _Optional[int] = ..., subject: _Optional[str] = ...) -> None: ...

class EditElementsRequest(_message.Message):
    __slots__ = ("model_hash", "changes", "check", "accept_documents")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    CHANGES_FIELD_NUMBER: _ClassVar[int]
    CHECK_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    changes: _containers.RepeatedCompositeFieldContainer[ElementChange]
    check: bool
    accept_documents: bool
    def __init__(self, model_hash: _Optional[str] = ..., changes: _Optional[_Iterable[_Union[ElementChange, _Mapping]]] = ..., check: _Optional[bool] = ..., accept_documents: _Optional[bool] = ...) -> None: ...

class ElementChange(_message.Message):
    __slots__ = ("set", "create", "remove")
    SET_FIELD_NUMBER: _ClassVar[int]
    CREATE_FIELD_NUMBER: _ClassVar[int]
    REMOVE_FIELD_NUMBER: _ClassVar[int]
    set: SetElementProperty
    create: CreateElement
    remove: RemoveElement
    def __init__(self, set: _Optional[_Union[SetElementProperty, _Mapping]] = ..., create: _Optional[_Union[CreateElement, _Mapping]] = ..., remove: _Optional[_Union[RemoveElement, _Mapping]] = ...) -> None: ...

class EditElementRef(_message.Message):
    __slots__ = ("qualified_name", "element_id", "created")
    QUALIFIED_NAME_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    CREATED_FIELD_NUMBER: _ClassVar[int]
    qualified_name: str
    element_id: str
    created: str
    def __init__(self, qualified_name: _Optional[str] = ..., element_id: _Optional[str] = ..., created: _Optional[str] = ...) -> None: ...

class SetElementProperty(_message.Message):
    __slots__ = ("element", "property", "value")
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    PROPERTY_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    element: EditElementRef
    property: str
    value: str
    def __init__(self, element: _Optional[_Union[EditElementRef, _Mapping]] = ..., property: _Optional[str] = ..., value: _Optional[str] = ...) -> None: ...

class CreateElement(_message.Message):
    __slots__ = ("handle", "owner", "member", "document")
    HANDLE_FIELD_NUMBER: _ClassVar[int]
    OWNER_FIELD_NUMBER: _ClassVar[int]
    MEMBER_FIELD_NUMBER: _ClassVar[int]
    DOCUMENT_FIELD_NUMBER: _ClassVar[int]
    handle: str
    owner: EditElementRef
    member: AddMemberEdit
    document: str
    def __init__(self, handle: _Optional[str] = ..., owner: _Optional[_Union[EditElementRef, _Mapping]] = ..., member: _Optional[_Union[AddMemberEdit, _Mapping]] = ..., document: _Optional[str] = ...) -> None: ...

class RemoveElement(_message.Message):
    __slots__ = ("element",)
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    element: EditElementRef
    def __init__(self, element: _Optional[_Union[EditElementRef, _Mapping]] = ...) -> None: ...

class EditElementsResponse(_message.Message):
    __slots__ = ("text_edits", "created", "removed", "findings", "documents", "content", "model_hash", "error", "failure", "change_index", "diagnostics", "referrers")
    TEXT_EDITS_FIELD_NUMBER: _ClassVar[int]
    CREATED_FIELD_NUMBER: _ClassVar[int]
    REMOVED_FIELD_NUMBER: _ClassVar[int]
    FINDINGS_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    FAILURE_FIELD_NUMBER: _ClassVar[int]
    CHANGE_INDEX_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    REFERRERS_FIELD_NUMBER: _ClassVar[int]
    text_edits: _containers.RepeatedCompositeFieldContainer[AppliedEdit]
    created: _containers.RepeatedCompositeFieldContainer[CreatedElement]
    removed: _containers.RepeatedScalarFieldContainer[str]
    findings: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    documents: _containers.RepeatedCompositeFieldContainer[EditedDocument]
    content: str
    model_hash: str
    error: str
    failure: EditFailure
    change_index: int
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    referrers: _containers.RepeatedCompositeFieldContainer[Referrer]
    def __init__(self, text_edits: _Optional[_Iterable[_Union[AppliedEdit, _Mapping]]] = ..., created: _Optional[_Iterable[_Union[CreatedElement, _Mapping]]] = ..., removed: _Optional[_Iterable[str]] = ..., findings: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., documents: _Optional[_Iterable[_Union[EditedDocument, _Mapping]]] = ..., content: _Optional[str] = ..., model_hash: _Optional[str] = ..., error: _Optional[str] = ..., failure: _Optional[_Union[EditFailure, str]] = ..., change_index: _Optional[int] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., referrers: _Optional[_Iterable[_Union[Referrer, _Mapping]]] = ...) -> None: ...

class CreatedElement(_message.Message):
    __slots__ = ("handle", "element_id", "qualified_name")
    HANDLE_FIELD_NUMBER: _ClassVar[int]
    ELEMENT_ID_FIELD_NUMBER: _ClassVar[int]
    QUALIFIED_NAME_FIELD_NUMBER: _ClassVar[int]
    handle: str
    element_id: str
    qualified_name: str
    def __init__(self, handle: _Optional[str] = ..., element_id: _Optional[str] = ..., qualified_name: _Optional[str] = ...) -> None: ...

class ImportDataRequest(_message.Message):
    __slots__ = ("model_hash", "imports", "import_as", "import_dry_run", "accept_documents")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    IMPORTS_FIELD_NUMBER: _ClassVar[int]
    IMPORT_AS_FIELD_NUMBER: _ClassVar[int]
    IMPORT_DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    imports: _containers.RepeatedCompositeFieldContainer[DataImport]
    import_as: str
    import_dry_run: bool
    accept_documents: bool
    def __init__(self, model_hash: _Optional[str] = ..., imports: _Optional[_Iterable[_Union[DataImport, _Mapping]]] = ..., import_as: _Optional[str] = ..., import_dry_run: _Optional[bool] = ..., accept_documents: _Optional[bool] = ...) -> None: ...

class DataImport(_message.Message):
    __slots__ = ("name", "content", "import_format", "import_map")
    NAME_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    IMPORT_FORMAT_FIELD_NUMBER: _ClassVar[int]
    IMPORT_MAP_FIELD_NUMBER: _ClassVar[int]
    name: str
    content: str
    import_format: str
    import_map: str
    def __init__(self, name: _Optional[str] = ..., content: _Optional[str] = ..., import_format: _Optional[str] = ..., import_map: _Optional[str] = ...) -> None: ...

class ImportDataResponse(_message.Message):
    __slots__ = ("files", "documents", "content", "model_hash", "error", "diagnostics")
    FILES_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    files: _containers.RepeatedCompositeFieldContainer[ImportedFile]
    documents: _containers.RepeatedCompositeFieldContainer[EditedDocument]
    content: str
    model_hash: str
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, files: _Optional[_Iterable[_Union[ImportedFile, _Mapping]]] = ..., documents: _Optional[_Iterable[_Union[EditedDocument, _Mapping]]] = ..., content: _Optional[str] = ..., model_hash: _Optional[str] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class ImportedFile(_message.Message):
    __slots__ = ("name", "values", "elements", "assignments")
    NAME_FIELD_NUMBER: _ClassVar[int]
    VALUES_FIELD_NUMBER: _ClassVar[int]
    ELEMENTS_FIELD_NUMBER: _ClassVar[int]
    ASSIGNMENTS_FIELD_NUMBER: _ClassVar[int]
    name: str
    values: int
    elements: int
    assignments: _containers.RepeatedCompositeFieldContainer[ImportedValue]
    def __init__(self, name: _Optional[str] = ..., values: _Optional[int] = ..., elements: _Optional[int] = ..., assignments: _Optional[_Iterable[_Union[ImportedValue, _Mapping]]] = ...) -> None: ...

class ImportedValue(_message.Message):
    __slots__ = ("element", "feature", "value", "redefines", "where", "description")
    ELEMENT_FIELD_NUMBER: _ClassVar[int]
    FEATURE_FIELD_NUMBER: _ClassVar[int]
    VALUE_FIELD_NUMBER: _ClassVar[int]
    REDEFINES_FIELD_NUMBER: _ClassVar[int]
    WHERE_FIELD_NUMBER: _ClassVar[int]
    DESCRIPTION_FIELD_NUMBER: _ClassVar[int]
    element: str
    feature: str
    value: str
    redefines: str
    where: str
    description: str
    def __init__(self, element: _Optional[str] = ..., feature: _Optional[str] = ..., value: _Optional[str] = ..., redefines: _Optional[str] = ..., where: _Optional[str] = ..., description: _Optional[str] = ...) -> None: ...

class ImportDiagramRequest(_message.Message):
    __slots__ = ("model_hash", "content", "view", "inline", "dry_run", "accept_documents", "structure")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    VIEW_FIELD_NUMBER: _ClassVar[int]
    INLINE_FIELD_NUMBER: _ClassVar[int]
    DRY_RUN_FIELD_NUMBER: _ClassVar[int]
    ACCEPT_DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    STRUCTURE_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    content: str
    view: str
    inline: bool
    dry_run: bool
    accept_documents: bool
    structure: bool
    def __init__(self, model_hash: _Optional[str] = ..., content: _Optional[str] = ..., view: _Optional[str] = ..., inline: _Optional[bool] = ..., dry_run: _Optional[bool] = ..., accept_documents: _Optional[bool] = ..., structure: _Optional[bool] = ...) -> None: ...

class ImportDiagramResponse(_message.Message):
    __slots__ = ("view", "edits", "unmatched", "unknown", "deleted", "notices", "documents", "content", "model_hash", "error", "diagnostics")
    VIEW_FIELD_NUMBER: _ClassVar[int]
    EDITS_FIELD_NUMBER: _ClassVar[int]
    UNMATCHED_FIELD_NUMBER: _ClassVar[int]
    UNKNOWN_FIELD_NUMBER: _ClassVar[int]
    DELETED_FIELD_NUMBER: _ClassVar[int]
    NOTICES_FIELD_NUMBER: _ClassVar[int]
    DOCUMENTS_FIELD_NUMBER: _ClassVar[int]
    CONTENT_FIELD_NUMBER: _ClassVar[int]
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    view: str
    edits: _containers.RepeatedCompositeFieldContainer[DiagramEdit]
    unmatched: _containers.RepeatedScalarFieldContainer[str]
    unknown: _containers.RepeatedScalarFieldContainer[str]
    deleted: _containers.RepeatedScalarFieldContainer[str]
    notices: _containers.RepeatedScalarFieldContainer[str]
    documents: _containers.RepeatedCompositeFieldContainer[EditedDocument]
    content: str
    model_hash: str
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    def __init__(self, view: _Optional[str] = ..., edits: _Optional[_Iterable[_Union[DiagramEdit, _Mapping]]] = ..., unmatched: _Optional[_Iterable[str]] = ..., unknown: _Optional[_Iterable[str]] = ..., deleted: _Optional[_Iterable[str]] = ..., notices: _Optional[_Iterable[str]] = ..., documents: _Optional[_Iterable[_Union[EditedDocument, _Mapping]]] = ..., content: _Optional[str] = ..., model_hash: _Optional[str] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ...) -> None: ...

class DiagramEdit(_message.Message):
    __slots__ = ("kind", "target", "new_name", "label", "cell")
    KIND_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    NEW_NAME_FIELD_NUMBER: _ClassVar[int]
    LABEL_FIELD_NUMBER: _ClassVar[int]
    CELL_FIELD_NUMBER: _ClassVar[int]
    kind: str
    target: str
    new_name: str
    label: str
    cell: str
    def __init__(self, kind: _Optional[str] = ..., target: _Optional[str] = ..., new_name: _Optional[str] = ..., label: _Optional[str] = ..., cell: _Optional[str] = ...) -> None: ...

class CompareResultsRequest(_message.Message):
    __slots__ = ("model_hash", "results", "actions", "runs", "seed", "draws", "clock_step", "observe", "engine")
    MODEL_HASH_FIELD_NUMBER: _ClassVar[int]
    RESULTS_FIELD_NUMBER: _ClassVar[int]
    ACTIONS_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    DRAWS_FIELD_NUMBER: _ClassVar[int]
    CLOCK_STEP_FIELD_NUMBER: _ClassVar[int]
    OBSERVE_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    model_hash: str
    results: str
    actions: _containers.RepeatedScalarFieldContainer[str]
    runs: int
    seed: int
    draws: str
    clock_step: float
    observe: _containers.RepeatedCompositeFieldContainer[ObservablePair]
    engine: str
    def __init__(self, model_hash: _Optional[str] = ..., results: _Optional[str] = ..., actions: _Optional[_Iterable[str]] = ..., runs: _Optional[int] = ..., seed: _Optional[int] = ..., draws: _Optional[str] = ..., clock_step: _Optional[float] = ..., observe: _Optional[_Iterable[_Union[ObservablePair, _Mapping]]] = ..., engine: _Optional[str] = ...) -> None: ...

class ObservablePair(_message.Message):
    __slots__ = ("stored", "feature")
    STORED_FIELD_NUMBER: _ClassVar[int]
    FEATURE_FIELD_NUMBER: _ClassVar[int]
    stored: str
    feature: str
    def __init__(self, stored: _Optional[str] = ..., feature: _Optional[str] = ...) -> None: ...

class CompareResultsResponse(_message.Message):
    __slots__ = ("configurations", "source", "error", "diagnostics", "failure_reason", "engine", "strength", "bounds")
    CONFIGURATIONS_FIELD_NUMBER: _ClassVar[int]
    SOURCE_FIELD_NUMBER: _ClassVar[int]
    ERROR_FIELD_NUMBER: _ClassVar[int]
    DIAGNOSTICS_FIELD_NUMBER: _ClassVar[int]
    FAILURE_REASON_FIELD_NUMBER: _ClassVar[int]
    ENGINE_FIELD_NUMBER: _ClassVar[int]
    STRENGTH_FIELD_NUMBER: _ClassVar[int]
    BOUNDS_FIELD_NUMBER: _ClassVar[int]
    configurations: _containers.RepeatedCompositeFieldContainer[ConfigurationComparison]
    source: str
    error: str
    diagnostics: _containers.RepeatedCompositeFieldContainer[Diagnostic]
    failure_reason: FailureReason
    engine: str
    strength: str
    bounds: _containers.RepeatedCompositeFieldContainer[Bound]
    def __init__(self, configurations: _Optional[_Iterable[_Union[ConfigurationComparison, _Mapping]]] = ..., source: _Optional[str] = ..., error: _Optional[str] = ..., diagnostics: _Optional[_Iterable[_Union[Diagnostic, _Mapping]]] = ..., failure_reason: _Optional[_Union[FailureReason, str]] = ..., engine: _Optional[str] = ..., strength: _Optional[str] = ..., bounds: _Optional[_Iterable[_Union[Bound, _Mapping]]] = ...) -> None: ...

class ConfigurationComparison(_message.Message):
    __slots__ = ("id", "name", "behavior", "target", "result_location", "status", "unresolved", "stored_runs", "stored_snapshots", "runs", "completed", "draws", "seed", "clock_step", "rows", "instances", "observables", "errors", "notes", "lines")
    ID_FIELD_NUMBER: _ClassVar[int]
    NAME_FIELD_NUMBER: _ClassVar[int]
    BEHAVIOR_FIELD_NUMBER: _ClassVar[int]
    TARGET_FIELD_NUMBER: _ClassVar[int]
    RESULT_LOCATION_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    UNRESOLVED_FIELD_NUMBER: _ClassVar[int]
    STORED_RUNS_FIELD_NUMBER: _ClassVar[int]
    STORED_SNAPSHOTS_FIELD_NUMBER: _ClassVar[int]
    RUNS_FIELD_NUMBER: _ClassVar[int]
    COMPLETED_FIELD_NUMBER: _ClassVar[int]
    DRAWS_FIELD_NUMBER: _ClassVar[int]
    SEED_FIELD_NUMBER: _ClassVar[int]
    CLOCK_STEP_FIELD_NUMBER: _ClassVar[int]
    ROWS_FIELD_NUMBER: _ClassVar[int]
    INSTANCES_FIELD_NUMBER: _ClassVar[int]
    OBSERVABLES_FIELD_NUMBER: _ClassVar[int]
    ERRORS_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    LINES_FIELD_NUMBER: _ClassVar[int]
    id: str
    name: str
    behavior: str
    target: str
    result_location: str
    status: str
    unresolved: str
    stored_runs: int
    stored_snapshots: int
    runs: int
    completed: int
    draws: str
    seed: int
    clock_step: float
    rows: _containers.RepeatedCompositeFieldContainer[SweepRow]
    instances: _containers.RepeatedCompositeFieldContainer[Instance]
    observables: _containers.RepeatedCompositeFieldContainer[ObservableComparison]
    errors: _containers.RepeatedScalarFieldContainer[str]
    notes: _containers.RepeatedScalarFieldContainer[str]
    lines: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, id: _Optional[str] = ..., name: _Optional[str] = ..., behavior: _Optional[str] = ..., target: _Optional[str] = ..., result_location: _Optional[str] = ..., status: _Optional[str] = ..., unresolved: _Optional[str] = ..., stored_runs: _Optional[int] = ..., stored_snapshots: _Optional[int] = ..., runs: _Optional[int] = ..., completed: _Optional[int] = ..., draws: _Optional[str] = ..., seed: _Optional[int] = ..., clock_step: _Optional[float] = ..., rows: _Optional[_Iterable[_Union[SweepRow, _Mapping]]] = ..., instances: _Optional[_Iterable[_Union[Instance, _Mapping]]] = ..., observables: _Optional[_Iterable[_Union[ObservableComparison, _Mapping]]] = ..., errors: _Optional[_Iterable[str]] = ..., notes: _Optional[_Iterable[str]] = ..., lines: _Optional[_Iterable[str]] = ...) -> None: ...

class ObservableComparison(_message.Message):
    __slots__ = ("stored", "feature", "unit", "tool", "pooled", "unstored", "run", "produced", "compared", "difference", "declared", "notes")
    STORED_FIELD_NUMBER: _ClassVar[int]
    FEATURE_FIELD_NUMBER: _ClassVar[int]
    UNIT_FIELD_NUMBER: _ClassVar[int]
    TOOL_FIELD_NUMBER: _ClassVar[int]
    POOLED_FIELD_NUMBER: _ClassVar[int]
    UNSTORED_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    PRODUCED_FIELD_NUMBER: _ClassVar[int]
    COMPARED_FIELD_NUMBER: _ClassVar[int]
    DIFFERENCE_FIELD_NUMBER: _ClassVar[int]
    DECLARED_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    stored: str
    feature: str
    unit: str
    tool: ComparedDistribution
    pooled: bool
    unstored: bool
    run: ComparedDistribution
    produced: int
    compared: bool
    difference: StatisticDifference
    declared: CaseStatistics
    notes: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, stored: _Optional[str] = ..., feature: _Optional[str] = ..., unit: _Optional[str] = ..., tool: _Optional[_Union[ComparedDistribution, _Mapping]] = ..., pooled: _Optional[bool] = ..., unstored: _Optional[bool] = ..., run: _Optional[_Union[ComparedDistribution, _Mapping]] = ..., produced: _Optional[int] = ..., compared: _Optional[bool] = ..., difference: _Optional[_Union[StatisticDifference, _Mapping]] = ..., declared: _Optional[_Union[CaseStatistics, _Mapping]] = ..., notes: _Optional[_Iterable[str]] = ...) -> None: ...

class ComparedDistribution(_message.Message):
    __slots__ = ("count", "min", "mean", "p50", "p90", "max", "deviation")
    COUNT_FIELD_NUMBER: _ClassVar[int]
    MIN_FIELD_NUMBER: _ClassVar[int]
    MEAN_FIELD_NUMBER: _ClassVar[int]
    P50_FIELD_NUMBER: _ClassVar[int]
    P90_FIELD_NUMBER: _ClassVar[int]
    MAX_FIELD_NUMBER: _ClassVar[int]
    DEVIATION_FIELD_NUMBER: _ClassVar[int]
    count: int
    min: float
    mean: float
    p50: float
    p90: float
    max: float
    deviation: float
    def __init__(self, count: _Optional[int] = ..., min: _Optional[float] = ..., mean: _Optional[float] = ..., p50: _Optional[float] = ..., p90: _Optional[float] = ..., max: _Optional[float] = ..., deviation: _Optional[float] = ...) -> None: ...

class StatisticDifference(_message.Message):
    __slots__ = ("min", "mean", "p50", "p90", "max")
    MIN_FIELD_NUMBER: _ClassVar[int]
    MEAN_FIELD_NUMBER: _ClassVar[int]
    P50_FIELD_NUMBER: _ClassVar[int]
    P90_FIELD_NUMBER: _ClassVar[int]
    MAX_FIELD_NUMBER: _ClassVar[int]
    min: str
    mean: str
    p50: str
    p90: str
    max: str
    def __init__(self, min: _Optional[str] = ..., mean: _Optional[str] = ..., p50: _Optional[str] = ..., p90: _Optional[str] = ..., max: _Optional[str] = ...) -> None: ...

class CaseStatistics(_message.Message):
    __slots__ = ("analysis", "rows", "notes")
    ANALYSIS_FIELD_NUMBER: _ClassVar[int]
    ROWS_FIELD_NUMBER: _ClassVar[int]
    NOTES_FIELD_NUMBER: _ClassVar[int]
    analysis: str
    rows: _containers.RepeatedCompositeFieldContainer[CaseStatistic]
    notes: _containers.RepeatedScalarFieldContainer[str]
    def __init__(self, analysis: _Optional[str] = ..., rows: _Optional[_Iterable[_Union[CaseStatistic, _Mapping]]] = ..., notes: _Optional[_Iterable[str]] = ...) -> None: ...

class CaseStatistic(_message.Message):
    __slots__ = ("statistic", "of", "tool", "run", "difference")
    STATISTIC_FIELD_NUMBER: _ClassVar[int]
    OF_FIELD_NUMBER: _ClassVar[int]
    TOOL_FIELD_NUMBER: _ClassVar[int]
    RUN_FIELD_NUMBER: _ClassVar[int]
    DIFFERENCE_FIELD_NUMBER: _ClassVar[int]
    statistic: str
    of: str
    tool: str
    run: str
    difference: str
    def __init__(self, statistic: _Optional[str] = ..., of: _Optional[str] = ..., tool: _Optional[str] = ..., run: _Optional[str] = ..., difference: _Optional[str] = ...) -> None: ...
