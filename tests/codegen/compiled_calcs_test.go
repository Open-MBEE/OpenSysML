package codegen_test

import (
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/codegen"
)

// compiledCase invokes one calc; the interpreter is the oracle for what the
// compiled program must print, or which failure it must report.
type compiledCase struct {
	calc string
	args []string
}

// wholeBeyondReal is an Integer no finite binary64 is near.
var wholeBeyondReal = "1" + strings.Repeat("0", 400)

// Develop compiles these initializers without charging their evaluation steps.
var pinInitializerCases = []compiledCase{
	{"UnusedPinInitial", []string{"2", "7"}}, {"UnusedPinInitial", []string{"11", "19"}},
	{"UnusedPinDefault", []string{"2", "7"}}, {"UnusedPinDefault", []string{"11", "19"}},
	{"DependentPinInitial", []string{"0"}}, {"DependentPinInitial", []string{"9"}},
	{"RationalSiblingInitial", []string{"0"}},
}

var compiledCases = []compiledCase{
	{"Fib", []string{"0"}}, {"Fib", []string{"1"}}, {"Fib", []string{"20"}},
	{"SumTo", []string{"0"}}, {"SumTo", []string{"1000"}}, {"SumTo", []string{"200000"}},
	{"Arith", []string{"7", "3"}}, {"Arith", []string{"-7", "3"}}, {"Arith", []string{"7", "0"}},
	{"Arith", []string{"9223372036854775807", "1"}},
	{"Quot", []string{"7", "2"}}, {"Quot", []string{"1", "3"}}, {"Quot", []string{"-1", "3"}},
	{"Quot", []string{"1", "0"}}, {"Quot", []string{"9007199254740993", "1"}},
	{"Quot", []string{"9223372036854775807", "-9223372036854775808"}},
	{"Quot", []string{"0", "-5"}}, {"Quot", []string{"0", "-9007199254740992"}}, {"Quot", []string{"0", "-18446744073709551616"}},
	{"Mixed", []string{"1.5", "3"}}, {"Mixed", []string{"0.1", "0"}},
	{"Pow", []string{"-4"}}, {"Pow", []string{"3037000500"}},
	{"RealPow", []string{"2.0", "0.5"}}, {"RealPow", []string{"0.0", "-1.0"}}, {"RealPow", []string{"-8.0", "0.5"}},
	{"RealPow", []string{"10.0", "400.0"}},
	{"Neg", []string{"5"}}, {"Neg", []string{"-9223372036854775808"}},
	{"Logic", []string{"false", "true", "0"}}, {"Logic", []string{"false", "false", "0"}},
	{"Logic", []string{"true", "true", "0"}}, {"Logic", []string{"true", "true", "5"}},
	{"ExactRational", []string{"6", "0.1"}}, {"ExactRational", []string{"5", "0.0"}}, {"ExactRational", []string{"7", "0.09"}},
	{"ExactRational", []string{"-6", "-1e308"}}, {"ExactRational", []string{"6", "0.1000000000000001"}},
	{"BoundNegative", []string{"0.1"}}, {"BoundNegative", []string{"0.10000000000000001"}},
	{"BoundQuotient", []string{"1", "3"}}, {"BoundQuotient", []string{"-1", "-3"}},
	{"BoundQuotient", []string{"1", "0"}}, {"BoundQuotient", []string{"6004799503160661", "18014398509481984"}},
	{"BoundQuotient", []string{"100000000000000000000", "300000000000000000000"}},
	{"BoundNumbers", []string{"0.3333333333333333", "0.33333333333333331"}},
	{"BoundNumbers", []string{"0.3333333333333333", "0.33333333333333334"}},
	{"RealAgainstNearest", []string{"1.00e-1"}}, {"RealAgainstNearest", []string{"0.10000000000000001"}},
	{"RealAgainstNearest", []string{"0.1"}}, {"RealAgainstNearest", []string{"0.1000000000000001"}}, {"RealAgainstNearest", []string{"0.09999999999999999"}}, {"RealAgainstNearest", []string{"-0.1"}}, {"RealAgainstNearest", []string{"1e308"}}, {"RealAgainstNearest", []string{"-1e308"}}, {"RealAgainstNearest", []string{"0.0"}},
	{"ExactWide", []string{"3"}}, {"ExactWide", []string{"-3"}}, {"ExactWide", []string{"0"}},
	{"NegativePower", []string{"3"}}, {"NegativePower", []string{"-2"}}, {"NegativePower", []string{"0"}},
	{"NegativePowerTiny", []string{"10"}}, {"NegativePowerTiny", []string{"1"}},
	{"ExactHeldInteger", []string{"3"}}, {"ExactHeldInteger", []string{"3.0"}}, {"ExactHeldInteger", []string{"0.5"}},
	{"ExactHeldCompare", []string{"3"}}, {"ExactHeldCompare", []string{"0.3"}}, {"ExactHeldCompare", []string{"2.5"}},
	{"Compare", []string{"2.0", "2"}}, {"Compare", []string{"2.5", "2"}}, {"Compare", []string{"0.1", "1"}},
	{"Sign", []string{"-9"}}, {"Sign", []string{"0"}}, {"Sign", []string{"3"}},
	{"FirstAbove", []string{"50"}}, {"FirstAbove", []string{"0"}},
	{"Collatz", []string{"27"}}, {"Collatz", []string{"1"}},
	{"Hypot", []string{"3.0", "4.0"}},
	{"Trailing", []string{"1.5", "2"}},
	{"Named", []string{"7", "3"}},
	{"Ratio", []string{"3", "4"}}, {"Ratio", []string{"0", "4"}},
	{"Even", []string{"7"}}, {"Even", []string{"10"}}, {"Even", []string{"100000"}}, // exceeds the recursion limit
	{"Big", []string{"1"}}, {"Big", []string{"0"}},
	{"Order", []string{"0", "9223372036854775807"}}, {"Order", []string{"3", "9223372036854775807"}},
	{"Order", []string{"3", "4"}},
	{"UntilLoop", []string{"0"}}, {"UntilLoop", []string{"-3"}}, {"UntilLoop", []string{"5"}},
	{"UntilOuter", []string{"0"}}, {"UntilOuter", []string{"3"}},
	{"WhileUntil", []string{"0"}}, {"WhileUntil", []string{"5"}}, {"WhileUntil", []string{"20"}},
	{"Hypot", []string{"1e-400", "4.0"}}, {"Hypot", []string{"1e-320", "4.0"}}, {"Hypot", []string{"1e400", "4.0"}},
	{"Hypot", []string{"0e-400", "4.0"}}, {"Hypot", []string{"3.0E0", "+4.0"}},
	{"fib", []string{"10"}}, {"Specialized", []string{"12"}}, {"ViaUsage", []string{"11"}},
	{"NamedOrder", []string{"0", "9223372036854775807"}}, {"NamedOrder", []string{"3", "4"}},
	{"OrderArgs", []string{"0", "9223372036854775807"}}, {"OrderArgs", []string{"3", "9223372036854775807"}},
	{"Nat", []string{"5"}}, {"Nat", []string{"0"}}, {"Nat", []string{"-1"}},
	{"Pos", []string{"2"}}, {"Pos", []string{"1"}}, {"Pos", []string{"0"}},
	{"PosLoc", []string{"2"}}, {"PosLoc", []string{"1"}},
	{"One", []string{"21"}},
	{"Collide", []string{"1"}},
	{"Lib::Sqrt", []string{"2.0"}}, {"Lib::Sqrt", []string{"0.0"}}, {"Lib::Sqrt", []string{"-1.0"}},
	{"Lib::Floor", []string{"2.5"}}, {"Lib::Floor", []string{"-2.5"}}, {"Lib::Floor", []string{"1e300"}}, {"Lib::Floor", []string{"9.3e18"}},
	{"Lib::RealExt", []string{"-1.5", "2.0"}}, {"Lib::RealExt", []string{"0.0", "-0.0"}},
	{"Lib::IntExt", []string{"-7", "3"}}, {"Lib::IntExt", []string{"-9223372036854775808", "0"}},
	{"Lib::MixedExt", []string{"2", "2.5"}}, {"Lib::MixedExt", []string{"3", "-0.5"}},
	{"Lib::IntAbs", []string{"-4"}}, {"Lib::IntAbs", []string{"-9223372036854775808"}},
	{"Lib::NatMax", []string{"3", "5"}}, {"Lib::NatMax", []string{"3", "-1"}}, {"Lib::NatMax", []string{"-2", "-1"}},
	{"Lib::Zero", []string{"0.0"}}, {"Lib::Zero", []string{"1.0"}}, {"Lib::Zero", []string{"0.5"}},
	{"Lib::Trig", []string{"0.5"}}, {"Lib::Trig", []string{"0.0"}}, {"Lib::Trig", []string{"1e308"}},
	{"Lib::Arc", []string{"0.5"}}, {"Lib::Arc", []string{"2.0"}},
	{"Lib::Deg", []string{"1.0"}}, {"Lib::Deg", []string{"1e308"}},
	{"Lib::Exp", []string{"1.0"}}, {"Lib::Exp", []string{"0.0"}}, {"Lib::Exp", []string{"710.0"}},
	{"Lib::Log", []string{"1000.0", "10.0"}}, {"Lib::Log", []string{"8.0", "2.0"}}, {"Lib::Log", []string{"9.0", "3.0"}},
	{"Lib::Log", []string{"9.0", "1.0"}}, {"Lib::Log", []string{"9.0", "0.0"}}, {"Lib::Log", []string{"-9.0", "3.0"}},
	{"Lib::Atan2", []string{"1.0", "1.0"}}, {"Lib::Atan2", []string{"0.0", "0.0"}}, {"Lib::Atan2", []string{"0.0", "-1.0"}},
	{"Lib::NamedLib", []string{"1.0", "-1.0"}},
	{"Seq::Sequence", []string{"5"}}, {"Seq::Sequence", []string{"0"}}, {"Seq::Library", []string{"2.5"}},
	{"Seq::Unbound", []string{"1"}},
	{"Seq::AddS", []string{"(1,2)"}}, {"Seq::AddS", []string{"null"}}, {"Seq::AddS", []string{"4"}}, {"Seq::AddS", []string{"(3)"}},
	{"Seq::AddS2", []string{"(1,2)"}}, {"Seq::AddS2", []string{"null"}}, {"Seq::AddS2", []string{"(3)"}},
	{"Seq::SubS2", []string{"(1,2)"}}, {"Seq::SubS2", []string{"null"}}, {"Seq::SubS2", []string{"(3)"}},
	{"Seq::SubR2", []string{"null"}}, {"Seq::SubR2", []string{"(0.5)"}},
	{"Seq::AddNull", []string{"4"}}, {"Seq::AddNulls", []string{"4"}}, {"Seq::SubNull", []string{"1.5"}},
	{"Seq::MulS2", []string{"null"}}, {"Seq::MulS2", []string{"(3)"}},
	{"Seq::AddR", []string{"(1.5)"}}, {"Seq::AddR", []string{"null"}},
	{"Seq::LtS", []string{"(1)"}}, {"Seq::LtS", []string{"(1,2)"}}, {"Seq::LtS", []string{"null"}}, {"Seq::LtS", []string{"0"}},
	{"Seq::AndS", []string{"(true)"}}, {"Seq::AndS", []string{"null"}}, {"Seq::AndS", []string{"(true,false)"}},
	{"Seq::AndS2", []string{"(true)"}}, {"Seq::AndS2", []string{"null"}},
	{"Seq::NotS", []string{"(true)"}}, {"Seq::NotS", []string{"null"}}, {"Seq::NotS", []string{"(true,true)"}},
	{"Seq::IfS", []string{"(true)"}}, {"Seq::IfS", []string{"null"}}, {"Seq::IfS", []string{"false"}},
	{"Seq::NegS", []string{"(3)"}}, {"Seq::NegS", []string{"null"}}, {"Seq::NegS", []string{"(1,2)"}},
	{"Seq::EqS", []string{"(1)"}}, {"Seq::EqS", []string{"null"}}, {"Seq::EqS", []string{"(1,2)"}}, {"Seq::EqS", []string{"2"}},
	{"Seq::EqS2", []string{"(1)"}}, {"Seq::EqS2", []string{"null"}}, {"Seq::EqS2", []string{"(1,2)"}},
	{"Seq::IdS", []string{"(1)"}}, {"Seq::IdS", []string{"null"}}, {"Seq::IdS", []string{"(1,2)"}},
	{"Seq::IdN", []string{"null"}}, {"Seq::IdN", []string{"1"}}, {"Seq::IdN", []string{"()"}},
	{"Seq::IdE", []string{"(1,2)", "(1,2)"}}, {"Seq::IdE", []string{"null", "null"}}, {"Seq::IdE", []string{"null", "1"}}, {"Seq::IdE", []string{"1", "(1)"}},
	{"Seq::IxS", []string{"(1,2)", "2"}}, {"Seq::IxS", []string{"(1,2)", "0"}}, {"Seq::IxS", []string{"(1,2)", "3"}}, {"Seq::IxS", []string{"null", "1"}}, {"Seq::IxS", []string{"4", "1"}},
	{"Seq::PowS", []string{"(3)"}}, {"Seq::PowS", []string{"(1,2)"}},
	{"Seq::WhS", []string{"false"}}, {"Seq::WhS", []string{"(false)"}}, {"Seq::WhS", []string{"null"}},
	{"Seq::RetS", []string{"(1,2)"}}, {"Seq::RetS", []string{"null"}}, {"Seq::RetS", []string{"(4)"}},
	{"Seq::LocS", []string{"(1,2)"}}, {"Seq::LocS", []string{"4"}},
	{"Seq::LocU", []string{"4"}}, {"Seq::LocU2", []string{"4"}},
	{"Seq::MinE", []string{"(3,1,2)"}}, {"Seq::MinE", []string{"null"}}, {"Seq::MinE", []string{"7"}},
	{"Seq::MinR", []string{"(3,1)"}},
	{"Seq::RedN", []string{"(1,2,3)"}}, {"Seq::RedN", []string{"null"}}, {"Seq::RedN", []string{"(7)"}},
	{"Seq::FA", []string{"(2,4)"}}, {"Seq::FA", []string{"null"}}, {"Seq::FA", []string{"(-1,0)"}},
	{"Seq::Col2", []string{"(1,2,3)"}}, {"Seq::Col2", []string{"null"}}, {"Seq::Col2", []string{"()"}},
	{"Seq::Sz", []string{"(1,2)"}}, {"Seq::Sz", []string{"null"}}, {"Seq::Sz", []string{"5"}},
	{"Seq::Hd", []string{"(1,2)"}}, {"Seq::Hd", []string{"null"}}, {"Seq::Hd", []string{"()"}},
	{"Seq::Hd2", []string{"(1,2)"}}, {"Seq::Hd2", []string{"null"}}, {"Seq::Hd2", []string{"()"}},
	{"Seq::CmpS", []string{"5", "(5)"}}, {"Seq::CmpS", []string{"5", "(5,5)"}}, {"Seq::CmpS", []string{"null", "null"}},
	{"Seq::CmpS", []string{"(1,2)", "(1,2)"}}, {"Seq::CmpS", []string{"(1,2)", "(1,3)"}}, {"Seq::CmpS", []string{"null", "()"}}, {"Seq::CmpS", []string{"()", "()"}},
	{"Seq::Nst", []string{"(1,2,3)"}}, {"Seq::Nst", []string{"null"}},
	{"Seq::Rng2", []string{"5"}}, {"Seq::Rng2", []string{"-2"}},
	{"Seq::M2", []string{"(1,2)"}}, {"Seq::M2", []string{"(1)"}}, {"Seq::M2", []string{"null"}}, {"Seq::M2", []string{"(1,2,3,4)"}},
	{"Seq::Ret2", []string{"(1,2)"}}, {"Seq::Ret2", []string{"(1)"}}, {"Seq::Ret2", []string{"null"}},
	{"Seq::Ass", []string{"(1,2)"}}, {"Seq::Ass", []string{"(1,2,3)"}}, {"Seq::Ass", []string{"null"}},
	{"Seq::LocM1", []string{"(1)"}}, {"Seq::LocM1", []string{"(1,2)"}}, {"Seq::LocM1", []string{"null"}},
	{"Seq::LocN", []string{"(1,2)"}}, {"Seq::LocN", []string{"(1,-2)"}}, {"Seq::LocN", []string{"null"}},
	{"Seq::LocAny2", []string{"(1,2)"}}, {"Seq::LocAny2", []string{"(1)"}}, {"Seq::LocAny2", []string{"(1,2,3)"}},
	{"Seq::Ret1", []string{"(1)"}}, {"Seq::Ret1", []string{"(1,2)"}}, {"Seq::Ret1", []string{"null"}},
	{"Seq::RetN", []string{"(1,2)"}}, {"Seq::RetN", []string{"(-1,2)"}}, {"Seq::RetN", []string{"null"}},
	{"Seq::Coal", []string{"(1,2)"}}, {"Seq::Coal", []string{"null"}}, {"Seq::Coal", []string{"(3)"}}, {"Seq::Coal", []string{"()"}},
	{"Seq::Tern", []string{"true", "(1,2)"}}, {"Seq::Tern", []string{"false", "(1,2)"}}, {"Seq::Tern", []string{"true", "null"}},
	{"Seq::Big", []string{"1000"}}, {"Seq::Big", []string{"1000000"}}, // the second exceeds the element budget
	{"Seq::Big2", []string{"1000000"}},
	{"Seq::LazyAnd", []string{"(1,2)", "9"}}, {"Seq::LazyAnd", []string{"(1,2,3,4,5,6)", "9"}}, {"Seq::LazyAnd", []string{"(1,2,3,4,5,6)", "2"}},
	{"Seq::LazyOr", []string{"()", "9"}}, {"Seq::LazyOr", []string{"(1,2)", "9"}}, {"Seq::LazyOr", []string{"(1,-2)", "2"}},
	{"Seq::LazyImp", []string{"()", "9"}}, {"Seq::LazyImp", []string{"(1,2)", "9"}}, {"Seq::LazyImp", []string{"(1,2)", "1"}},
	{"Seq::LazyBig", []string{"()", "1000000"}}, {"Seq::LazyBig", []string{"(1)", "1000000"}}, {"Seq::LazyBig", []string{"(1)", "3"}},
	{"Seq::BodyLoc", []string{"(1,2,3)"}}, {"Seq::BodyLoc", []string{"null"}}, {"Seq::BodyLoc", []string{"4"}},
	{"Seq::BodySel", []string{"(1,2,3)"}}, {"Seq::BodySel", []string{"()"}},
	{"Seq::BodyUnread", []string{"(1,2,3)"}}, // the local is never read, so its failing initializer never runs
	{"Seq::BodyCond", []string{"(1,2)"}}, {"Seq::BodyCond", []string{"(1,2,3)"}},
	{"Seq::BodyDoc", []string{"(1,2,3)"}}, {"Seq::BodyDoc", []string{"null"}},
	{"Seq::Cnt", []string{"(1,2,3)"}}, {"Seq::Cnt", []string{"null"}}, {"Seq::Cnt", []string{"(1,3)"}},
	{"Seq::IncAt", []string{"(1,2)", "1"}}, {"Seq::IncAt", []string{"(1,2)", "3"}}, {"Seq::IncAt", []string{"(1,2)", "4"}}, {"Seq::IncAt", []string{"null", "1"}}, {"Seq::IncAt", []string{"null", "2"}},
	{"Seq::Sub3", []string{"(1,2,3)", "1", "2"}}, {"Seq::Sub3", []string{"(1,2,3)", "2", "1"}}, {"Seq::Sub3", []string{"(1,2,3)", "0", "2"}}, {"Seq::Sub3", []string{"(1,2,3)", "1", "4"}}, {"Seq::Sub3", []string{"null", "1", "1"}},
	{"Seq::Sub2", []string{"(1,2,3)", "2"}}, {"Seq::Sub2", []string{"(1,2,3)", "4"}}, {"Seq::Sub2", []string{"(1,2,3)", "5"}}, {"Seq::Sub2", []string{"null", "1"}},
	{"Seq::ExAt1", []string{"(1,2,3)", "1"}}, {"Seq::ExAt1", []string{"(1,2,3)", "3"}}, {"Seq::ExAt1", []string{"(1,2,3)", "5"}}, {"Seq::ExAt1", []string{"null", "1"}},
	{"Seq::NullElems", []string{"2"}}, {"Seq::NullElemsReal", []string{"2"}}, {"Seq::NullElemsText", []string{`"x"`}}, {"Seq::NullElemsSame", []string{"2"}}, {"Seq::NullElemsSame", []string{"1"}},
	{"Seq::ExAt", []string{"(1,2,3)", "1", "2"}}, {"Seq::ExAt", []string{"(1,2,3)", "0", "2"}}, {"Seq::ExAt", []string{"null", "1", "1"}}, {"Seq::ExAt", []string{"4", "1", "1"}},
	{"Seq::ExAt", []string{"(1,2,3)", "4", "4"}}, {"Seq::ExAt", []string{"(1,2,3)", "5", "5"}}, {"Seq::ExAt", []string{"(1,2,3)", "2", "9"}}, {"Seq::ExAt", []string{"(1,2,3)", "2", "9223372036854775807"}},
	{"Seq::ExAt", []string{"(1,2,3)", "3", "2"}}, {"Seq::ExAt", []string{"(1,2,3)", "3", "1"}}, {"Seq::ExAt", []string{"(1,2,3)", "1", "0"}}, {"Seq::ExAt", []string{"null", "2", "2"}},
	{"Seq::ForR", []string{"(1,2,3)"}}, {"Seq::ForR", []string{"null"}}, {"Seq::ForR", []string{"4"}},
	{"Seq::Churn", []string{"0"}}, {"Seq::Churn", []string{"7"}},
	{"Seq::ChurnFor", []string{"0"}}, {"Seq::ChurnFor", []string{"9"}},
	{"Seq::ChurnNest", []string{"0"}}, {"Seq::ChurnNest", []string{"5"}},
	{"Seq::UntilSeq", []string{"1"}}, {"Seq::UntilSeq", []string{"50"}}, {"Seq::UntilSeq", []string{"1000"}},
	{"Seq::ForB", []string{"4"}}, {"Seq::ForB", []string{"0"}}, {"Seq::ForEmpty", []string{"4"}},
	{"Seq::RS", []string{"(1,2,3)"}}, {"Seq::RS", []string{"null"}}, {"Seq::RS", []string{"4"}},
	{"Seq::MaxS", []string{"(1.5,2.5)"}}, {"Seq::MaxS", []string{"null"}},
	{"Seq::UniqI", []string{"(2,3)"}}, {"Seq::UniqI", []string{"(2,2)"}}, {"Seq::UniqI", []string{"(1,2)"}}, {"Seq::UniqI", []string{"null"}},
	{"Seq::UniqR", []string{"(1.5,2.5)"}}, {"Seq::UniqR", []string{"(0.0,-0.0)"}}, {"Seq::UniqR", []string{"(1.5,2.5,1.5)"}},
	{"Seq::UniqB", []string{"(true,false)"}}, {"Seq::UniqB", []string{"(false,true,false)"}},
	{"Seq::UniqAs", []string{"3"}}, {"Seq::UniqAs", []string{"4"}},
	{"Seq::UniqLoc", []string{"(1,2)"}}, {"Seq::UniqLoc", []string{"(1,1)"}},
	{"Seq::UniqLocInit", []string{"(1,2)"}}, {"Seq::UniqLocInit", []string{"(1,1)"}},
	{"Seq::UniqLocFree", []string{"(1,2)"}}, {"Seq::UniqLocFree", []string{"(1,1)"}},
	{"Seq::UniqLocAny", []string{"(1,1)"}},
	{"Overloads::Picks::PickInt", []string{"7"}}, {"Overloads::Picks::PickReal", []string{"7.0"}}, {"Overloads::Picks::PickFlag", []string{"true"}},
	{"Overloads::Picks::PickQualified", []string{"7"}}, {"Overloads::Picks::PickQualified", []string{"-7"}},
	{"Rec::Read", []string{"1.5"}},
	{"Rec::Local", []string{"1.5"}},
	{"Rec::Named", []string{"1.5"}},
	{"Rec::SameObject", []string{"1.5"}},
	{"Rec::Alias", []string{"1.5"}},
	{"Rec::EqualFeatures", []string{"1.5"}},
	{"Rec::EqualIdent", []string{"1.5"}},
	{"Rec::NotEqual", []string{"1.5"}},
	{"Rec::Nested", []string{"1.5"}},
	{"Rec::Chained", []string{"1.5"}},
	{"Rec::Receiver", []string{"1.5"}},
	{"Rec::ReceiverInner", []string{"1.5"}},
	{"Rec::Passed", []string{"1.5"}},
	{"Rec::Stored", []string{"1.5"}},
	{"Rec::ClosureSame", []string{"1.5"}},
	{"Rec::ClosureOther", []string{"1.5"}},
	{"Rec::Defaulted", []string{"1.5"}},
	{"Rec::Overridden", []string{"1.5"}},
	{"Rec::DefaultedTenth", []string{"1.5"}},
	{"Rec::SeqFeature", []string{"1.5"}},
	{"Rec::SeqEmpty", []string{"1.5"}},
	{"Rec::InSeq", []string{"1.5"}},
	{"Rec::SeqIdent", []string{"1.5"}},
	{"Rec::Returned", []string{"1.5"}},
	{"Rec::IntKept", []string{"1.5"}},
	{"Rec::RecVsNum", []string{"1.5"}},
	{"Rec::NullCmp", []string{"1.5"}},
	{"Rec::TooMany", []string{"1.5"}},
	{"Rec::Steps", []string{"1.5"}},
	{"Rec::UnsetRead", []string{"1.5"}},
	{"Rec::UnsetNull", []string{"1.5"}},
	{"Rec::UnsetTwo", []string{"1.5"}},
	{"Rec::UnsetIdent", []string{"1.5"}},
	{"Rec::UnsetAlias", []string{"1.5"}},
	{"Rec::UnsetVsValue", []string{"1.5"}},
	{"Rec::UnsetAdd", []string{"1.5"}},
	{"Rec::UnsetAddRight", []string{"1.5"}},
	{"Rec::UnsetNeg", []string{"1.5"}},
	{"Rec::UnsetLt", []string{"1.5"}},
	{"Rec::UnsetMul", []string{"1.5"}},
	{"Rec::UnsetPow", []string{"1.5"}},
	{"Rec::UnsetSize", []string{"1.5"}},
	{"Rec::UnsetEmpty", []string{"1.5"}},
	{"Rec::UnsetCoalesce", []string{"1.5"}},
	{"Rec::UnsetLocal", []string{"1.5"}},
	{"Rec::UnsetLocalEq", []string{"1.5"}},
	{"Rec::UnsetCond", []string{"1.5"}},
	{"Rec::UnsetAnd", []string{"1.5"}},
	{"Rec::UnsetNot", []string{"1.5"}},
	{"Rec::UnsetBoolRead", []string{"1.5"}},
	{"Rec::UnsetNested", []string{"1.5"}},
	{"Rec::UnsetRecord", []string{"1.5"}},
	{"Rec::UnsetInt", []string{"1.5"}},
	{"Rec::UnsetIntAdd", []string{"1.5"}},
	{"Rec::UnsetPassed", []string{"1.5"}},
	{"Rec::UnsetNatural", []string{"1.5"}},
	{"Rec::UnsetDefault", []string{"1.5"}},
	{"Rec::UnsetString", []string{"1.5"}},
	{"Rec::UnsetThenSet", []string{`"ab"`, "1"}}, {"Rec::UnsetThenSet", []string{`"ab"`, "40"}},
	{"Rec::UnsetOrSet", []string{`"ab"`, "false"}}, {"Rec::UnsetOrSet", []string{`"ab"`, "true"}},
	{"Rec::KeptFeatures", []string{`"ab"`, "1"}}, {"Rec::KeptFeatures", []string{`"ab"`, "40"}},
	{"Closure::KeptStr", []string{`"abc"`, "1"}}, {"Closure::KeptStr", []string{`"abc"`, "40"}},
	{"Closure::KeptSeq", []string{"1.5", "1"}}, {"Closure::KeptSeq", []string{"1.5", "40"}},
	{"Closure::KeptWords", []string{`"a"`, "1"}}, {"Closure::KeptWords", []string{`"a"`, "40"}},
	{"Rec::UnsetConcat", []string{"1.5"}},
	{"Rec::UnsetStep", []string{"1.5"}},
	{"Rec::UnsetIntToNat", []string{"1.5"}},
	{"Rec::UnsetNatToPos", []string{"1.5"}},
	{"Rec::UnsetPosToNat", []string{"1.5"}},
	{"Rec::UnsetDeclPos", []string{"1.5"}},
	{"Rec::UnsetAssignPos", []string{"1.5"}},
	{"Rec::UnsetFieldPos", []string{"1.5"}},
	{"Rec::UnsetResultPos", []string{"1.5"}},
	{"Rec::UnsetResultNat", []string{"1.5"}},
	{"Rec::UnsetAssigned", []string{"1.5"}}, {"Rec::UnsetAssigned", []string{"-1.5"}},
	{"Rec::UnsetIf", []string{"1.5"}}, {"Rec::UnsetIf", []string{"-1.5"}},
	{"Rec::UnsetIfInt", []string{"1.5"}}, {"Rec::UnsetIfInt", []string{"-1.5"}},
	{"Rec::Chosen", []string{"true"}}, {"Rec::Chosen", []string{"false"}},
	{"Rec::Range", []string{"3"}}, {"Rec::Range", []string{"-1"}},
	{"Closure::Pick", []string{"true"}}, {"Closure::Pick", []string{"false"}},
	{"Closure::PickId", []string{"true"}}, {"Closure::PickId", []string{"false"}},
	{"Closure::PickApply", []string{"true", "3.0"}}, {"Closure::PickApply", []string{"false", "3.0"}},
	{"Closure::Chosen", []string{"true", "3.0"}}, {"Closure::Chosen", []string{"false", "3.0"}},
	{"Closure::Stored", []string{"true", "3.0"}}, {"Closure::Stored", []string{"false", "3.0"}},
	{"Closure::Reassigned", []string{"true", "3.0"}}, {"Closure::Reassigned", []string{"false", "3.0"}},
	{"Closure::Eq", []string{"true", "true"}}, {"Closure::Eq", []string{"true", "false"}},
	{"Closure::Ident", []string{"false", "false"}}, {"Closure::Ident", []string{"false", "true"}},
	{"Closure::Neq", []string{"true"}}, {"Closure::Neq", []string{"false"}},
	{"Closure::EqNum", []string{"true"}},
	{"Closure::SameSq", []string{"true"}}, {"Closure::SameSq", []string{"false"}},
	{"Closure::Pair", nil}, {"Closure::AnyOne", []string{"4"}}, {"Closure::PairUntyped", nil}, {"Closure::PairApply", []string{"3.0"}},
	{"Closure::MixedKind", []string{"true", "4.0"}}, {"Closure::MixedKind", []string{"false", "4.0"}}, {"Closure::MixedKind", []string{"false", "-4.0"}},
	{"Closure::ToStr", []string{"true"}}, {"Closure::ToStr", []string{"false"}},
	{"Closure::ReturnedApply", []string{"3.0"}},
	{"Closure::NullF", []string{"true"}}, {"Closure::NullF", []string{"false"}},
	{"Closure::Includes", []string{"true"}}, {"Closure::Includes", []string{"false"}},
	{"Closure::Unique", []string{"true"}}, {"Closure::Unique", []string{"false"}},
	{"Closure::SeqFmt", []string{"true"}}, {"Closure::SeqFmt", []string{"false"}},
	{"Closure::Indexed", []string{"true"}}, {"Closure::Indexed", []string{"false"}},
	{"Closure::Selected", []string{"true"}}, {"Closure::Selected", []string{"false"}},
	{"Closure::Lt", []string{"true"}}, {"Closure::Plus", []string{"true"}}, {"Closure::Neg", []string{"true"}},
	{"Closure::Not", []string{"true"}}, {"Closure::MulR", []string{"false"}}, {"Closure::CondF", []string{"true"}},
	{"Closure::StmtIf", []string{"true"}},
	{"Closure::Local", []string{"2.0", "3.0"}},
	{"Closure::Mk", []string{"2.0"}}, {"Closure::MkApply", []string{"2.0", "3.0"}},
	{"Closure::MkSame", []string{"1.0"}}, {"Closure::MkTwice", []string{"1.0"}}, {"Closure::MkPair", []string{"2.0"}},
	{"Closure::Late", []string{"1.0"}},
	{"Closure::Rec", []string{"1.0"}}, {"Closure::Rec", []string{"0.5"}},
	{"Closure::Sib", []string{"1.0"}}, {"Closure::SibEq", []string{"1.0"}},
	{"Closure::Inner", []string{"1.0"}},
	{"Closure::ChooseClosure", []string{"true", "2.0"}}, {"Closure::ChooseClosure", []string{"false", "2.0"}},
	{"Closure::IntClosure", []string{"3"}}, {"Closure::IntClosure", []string{"4611686018427387904"}},
	{"Closure::ClosureSeq", []string{"1.0"}}, {"Closure::ClosureUnique", []string{"1.0"}},
	{"Closure::StrClosure", []string{`"héllo"`, "3"}}, {"Closure::StrClosure", []string{`"hi"`, "2"}},
	{"Closure::SeqClosure", []string{"1.5"}},
	{"Closure::FnClosure", []string{"true"}}, {"Closure::FnClosure", []string{"false"}},
	{"Closure::BoolClosure", []string{"true"}}, {"Closure::BoolClosure", []string{"false"}},
	{"Closure::EnumClosure", []string{"Compiled::E::Color::red"}}, {"Closure::EnumClosure", []string{"Compiled::E::Color::blue"}},
	{"Fn::ApplySq", []string{"3.0"}}, {"Fn::ApplySq", []string{"1e200"}},
	{"Fn::ApplyUsage", []string{"3.0"}},
	{"Fn::ApplyRecip", []string{"4.0"}}, {"Fn::ApplyRecip", []string{"0.0"}},
	{"Fn::ApplySqrt", []string{"2.0"}}, {"Fn::ApplySqrt", []string{"-1.0"}},
	{"Fn::ApplyFloor", []string{"-2.5"}}, {"Fn::ApplyFloor", []string{"1e300"}},
	{"Fn::CondApply", []string{"true", "3.0"}}, {"Fn::CondApply", []string{"false", "3.0"}},
	{"Fn::PassSq", []string{"4.0"}},
	{"Fn::IterateSq", []string{"3", "2.0"}}, {"Fn::IterateSq", []string{"0", "2.0"}}, {"Fn::IterateSq", []string{"12", "2.0"}},
	{"Fn::TwoSq", []string{"4.0"}},
	{"Fn::ByNameSq", []string{"3.0"}},
	{"Fn::IntBoth", []string{"1"}}, {"Fn::IntBoth", []string{"2"}},
	{"Fn::Fold2Add", []string{"1.5", "2.0"}},
	{"Fn::TypedSq", []string{"3.0"}}, {"Fn::TypedUsage", []string{"3.0"}}, {"Fn::TypedSub", []string{"3.0"}},
	{"Fn::QualSq", []string{"3.0"}}, {"Fn::QualByNameSq", []string{"3.0"}},
	{"Fn::QualRecipRange", []string{"(1.0,2.0)"}}, {"Fn::QualRecipRange", []string{"(1.0,0.0,2.0)"}},
	{"Fn::SqRange", []string{"(1.0,2.0,3.0)"}}, {"Fn::SqRange", []string{"null"}}, {"Fn::SqRange", []string{"2.0"}}, {"Fn::SqRange", []string{"()"}},
	{"Fn::RecipRange", []string{"(1.0,2.0)"}}, {"Fn::RecipRange", []string{"(1.0,0.0,2.0)"}},
	{"Fn::HalfDomain", []string{"(1.0,2.0)"}}, {"Fn::HalfDomain", []string{"null"}}, {"Fn::HalfDomain", []string{"()"}}, {"Fn::HalfDomain", []string{"2.0"}},
	{"Fn::IncBoth", []string{"(1,2)"}}, {"Fn::IncBoth", []string{"null"}},
	{"Fn::QuarterRange", []string{"(1,1)"}}, {"Fn::QuarterRange", []string{"(1,2,3)"}},
	{"Fn::SqrtRange", []string{"(4.0,9.0)"}}, {"Fn::SqrtRange", []string{"(4.0,-1.0)"}},
	{"Fn::UsageRange", []string{"(3.0)"}},
	{"Fn::SumRange", []string{"(1.0,2.0)"}}, {"Fn::SumRange", []string{"null"}},
	{"Fn::ParenSample", []string{"(2.0,3.0)"}}, {"Fn::ParenDomain", []string{"(2.0,4.0)"}}, {"Fn::ParenDomain", []string{"(2.0,0.0)"}}, {"Fn::ParenApply", []string{"3.0"}},
	{"Fn::NullDomain", []string{"1.0"}}, {"Fn::NullRange", []string{"1"}}, {"Fn::NullSqrtRange", []string{"1.0"}}, {"Fn::NullSum", []string{"1.5"}},
	{"Fn::NullAbsRange", []string{"1"}}, {"Fn::NullAbsDomain", []string{"1"}},
	{"Fn::BodySample", []string{"(1,2,3)"}}, {"Fn::BodySample", []string{"null"}}, {"Fn::BodySample", []string{"0"}},
	{"Fn::BodySampleRecip", []string{"(2.0,4.0)"}}, {"Fn::BodySampleRecip", []string{"(2.0,1.0,4.0)"}},
	{"Fn::BodySampleUnread", []string{"(2.0,0.0)"}},
	// The recursion budget is 10000 frames: the entry calc, Sample, and Down n+1 times.
	{"Fn::DownDirect", []string{"9998"}}, {"Fn::DownDirect", []string{"9999"}},
	{"Fn::DownRange", []string{"9997"}}, {"Fn::DownRange", []string{"9998"}},
	{"Fn::DownDomain", []string{"9997"}}, {"Fn::DownDomain", []string{"9998"}},
	// The domain is computed before Sample's frame: the entry calc and Deep n+1 times.
	{"Fn::DeepRange", []string{"9998"}}, {"Fn::DeepRange", []string{"9999"}},
	{"Fn::DeepDomain", []string{"9998"}}, {"Fn::DeepDomain", []string{"9999"}},
	{"Lib::IntExt", []string{"18446744073709551616", "-18446744073709551616"}},
	{"Wide::Lit", []string{"3"}}, {"Wide::Lit", []string{"0"}},
	{"Wide::Pow", []string{"2"}}, {"Wide::Pow", []string{"-3"}}, {"Wide::Pow", []string{"1"}},
	{"Wide::Halves", []string{"2"}}, {"Wide::Halves", []string{"-7"}},
	{"Wide::Mod", []string{"2"}}, {"Wide::Mod", []string{"-3"}},
	{"Wide::Huge", []string{"1"}}, {"Wide::Huge", []string{"2"}}, // the second exceeds the Integer size limit
	{"Wide::Sum", []string{"(9223372036854775807,9223372036854775807,-18446744073709551614)"}},
	{"Wide::Sum", []string{"(9223372036854775807,9223372036854775807)"}},
	{"Wide::Product", []string{"(4294967296,4294967296,4294967296)"}},
	{"Wide::Idx", []string{"(1,2)", "2"}}, {"Wide::Idx", []string{"(1,2)", "9223372036854775808"}},
	{"Wide::Idx", []string{"(18446744073709551616,2)", "1"}},
	{"Wide::Rng", []string{"9223372036854775806"}}, {"Wide::Rng", []string{"-9223372036854775809"}},
	{"Wide::Uniq", []string{"(18446744073709551616,18446744073709551617)"}},
	{"Wide::Uniq", []string{"(18446744073709551616,18446744073709551616)"}},
	{"Wide::Has", []string{"(18446744073709551616,3)", "18446744073709551616"}},
	{"Wide::Has", []string{"(18446744073709551616,3)", "18446744073709551617"}},
	{"Wide::Gt", []string{"9007199254740993", "9007199254740992.0"}}, {"Wide::Gt", []string{"9223372036854775807", "9223372036854775807.0"}},
	{"Wide::Gt", []string{"18446744073709551617", "18446744073709551616.0"}}, {"Wide::Gt", []string{"-18446744073709551617", "-1e300"}},
	{"Wide::Lt", []string{"9007199254740992.0", "9007199254740993"}}, {"Wide::Lt", []string{"1e300", "18446744073709551616"}},
	{"Wide::Widen", []string{"9007199254740993"}}, {"Wide::Widen", []string{"18446744073709551617"}},
	{"Wide::Nat", []string{"4294967296"}}, {"Wide::Nat", []string{"-18446744073709551616"}},
	{"Wide::Least", []string{"(18446744073709551616,-18446744073709551616,3)"}},
	{"Wide::Compare", []string{"-18446744073709551616", "18446744073709551616"}}, {"Wide::Compare", []string{"18446744073709551616", "18446744073709551616"}},
	{"Wide::Fact", []string{"30"}}, {"Wide::Fact", []string{"0"}}, {"Wide::Fact", []string{"170"}},
	{"Wide::Climb", []string{"4294967296"}}, {"Wide::Climb", []string{"3"}},
	{"Wide::Powers", []string{"5"}}, {"Wide::Powers", []string{"40"}}, {"Wide::PowerSum", []string{"6"}}, {"Wide::PowerSum", []string{"33"}},
	{"Wide::InRecord", []string{"4294967296"}}, {"Wide::InRecord", []string{"-3"}}, {"Wide::InRecord", []string{"-18446744073709551617"}},
	{"Wide::Captured", []string{"4294967296"}}, {"Wide::Captured", []string{"2"}}, {"Wide::Captured", []string{"-18446744073709551617"}},
	{"Wide::Text", []string{"4294967296"}}, {"Wide::Text", []string{"-5"}}, {"Wide::Digits", []string{"123456789"}}, {"Wide::Digits", []string{"-18446744073709551617"}},
	{"Wide::InReal", []string{"4294967296"}}, {"Wide::InReal", []string{"3"}},
	{"Wide::Floored", []string{"1e30"}}, {"Wide::Floored", []string{"-2.5"}}, {"Wide::Floored", []string{"-9223372036854775809.0"}},
	{"Wide::Extremes", []string{"(-9223372036854775808,9223372036854775807)"}}, {"Wide::Extremes", []string{"(18446744073709551616,-5)"}},
	{"Wide::Whole", []string{"18446744073709551617"}}, {"Wide::Whole", []string{"-9007199254740993"}}, {"Wide::Floored", []string{"9007199254740993"}},
	{"Wide::RealAbs", []string{"-18446744073709551617"}}, {"Wide::RealAbs", []string{wholeBeyondReal}}, {"Wide::RealAbs", []string{"-" + wholeBeyondReal}},
	{"Wide::RealMost", []string{wholeBeyondReal, "1.0"}}, {"Wide::RealMost", []string{"-" + wholeBeyondReal, "1.0"}}, {"Wide::RealMost", []string{"18446744073709551617", "1.0"}},
	{"Wide::RealLeast", []string{wholeBeyondReal, "1.0"}}, {"Wide::RealLeast", []string{"-" + wholeBeyondReal, "1.0"}},
	{"Wide::Span", []string{"18446744073709551616", "18446744073709551616"}}, {"Wide::Span", []string{"9223372036854775806", "9223372036854775809"}},
	{"Wide::Span", []string{"-18446744073709551617", "-18446744073709551615"}}, {"Wide::Span", []string{"18446744073709551616", "5"}},
	{"Wide::SpanSize", []string{"-9223372036854775808", "9223372036854775807"}}, {"Wide::SpanSize", []string{"0", "18446744073709551616"}},
	{"Wide::SpanSize", []string{"18446744073709551616", "18446744073709551715"}},
	{"Closure::IntClosure", []string{"18446744073709551616"}}, {"Num::Twice", []string{"18446744073709551616"}},
	{"Neg", []string{"-18446744073709551616"}}, {"Lib::IntAbs", []string{"-18446744073709551616"}}, {"Str::IntStr", []string{"-123456789012345678901234567890"}},
	{"Loop::Churn", []string{"7.0"}}, {"Loop::ChurnFor", []string{"9"}}, {"Loop::ChurnNest", []string{"5.0"}},
	{"Num::Keep", []string{"3"}}, {"Num::Keep", []string{"3.0"}}, {"Num::Keep", []string{"-0.0"}},
	{"Num::Local", []string{"3"}}, {"Num::Twice", []string{"3"}}, {"Num::Twice", []string{"9223372036854775807"}},
	{"Num::Plus", []string{"3", "0.5"}}, {"Num::Half", []string{"3"}}, {"Num::Half", []string{"4"}},
	{"Num::Recip", []string{"3"}}, {"Num::Recip", []string{"0"}}, {"Num::Square", []string{"3"}},
	{"Num::Same", []string{"3"}}, {"Num::Same", []string{"4"}}, {"Num::SameReal", []string{"3"}},
	{"Num::Equal", []string{"3"}}, {"Num::Equal", []string{"4"}},
	{"Num::Less", []string{"3", "3.5"}}, {"Num::Less", []string{"9007199254740993", "9007199254740992.0"}},
	{"Num::Pick", []string{"true", "3"}}, {"Num::Pick", []string{"false", "3"}},
	{"Num::Assigned", []string{"0"}}, {"Num::Assigned", []string{"4"}},
	{"Num::Identity", []string{"3.0", "3"}}, {"Num::Identity", []string{"3", "3"}},
	{"Num::MixLit", []string{"1"}}, {"Num::Collect", []string{"(1,2.5)"}}, {"Num::Collect", []string{"(1.5,2.5)"}}, {"Num::Collect", []string{"null"}},
	{"Num::Sum", []string{"1"}}, {"Num::SumInts", []string{"1"}}, {"Num::Least", []string{"1"}}, {"Num::Least", []string{"3"}},
	{"Num::Unique", []string{"1"}}, {"Num::Unique", []string{"2"}}, {"Num::Has", []string{"3"}}, {"Num::Has", []string{"4"}},
	{"Num::Coalesce", []string{"null"}}, {"Num::Coalesce", []string{"(4)"}},
	{"Num::Equality", []string{"(1,2)", "(1.0,2.0)"}}, {"Num::Equality", []string{"(1,2)", "(1.0,2.5)"}}, {"Num::Equality", []string{"null", "()"}},
	{"Num::SameSeq", []string{"(1,2)", "(2.0,1.0)"}}, {"Num::SameSeq", []string{"(1)", "(1.5)"}},
	{"Num::SameSeq", []string{"(1)", "(1.0)"}}, {"Num::SameSeq", []string{"(1,2)", "(1.0,2.0)"}}, {"Num::SameSeq", []string{"(1,2)", "(1,2)"}},
	{"Num::SameLit", nil}, {"Num::SameMix", nil},
	{"Num::SameParam", []string{"1.0"}}, {"Num::SameParam", []string{"1"}}, {"Num::SameParam", []string{"2.5"}},
	{"Num::SameHeld", []string{"1"}}, {"Num::SameHeldInt", []string{"1"}}, {"Num::SameHeldInt", []string{"2"}},
	{"Num::IdSeq", []string{"(1,2)", "(1.0,2.0)"}}, {"Num::IdSeq", []string{"(1,2)", "(1,2)"}}, {"Num::IdSeq", []string{"(1)", "(1.0)"}},
	{"Num::IdMix", nil}, {"Num::IdMixKept", nil}, {"Num::NidMix", nil}, {"Num::EqMix", nil},
	{"Num::IdParam", []string{"1.0"}}, {"Num::IdParam", []string{"1"}},
	{"Num::IdHeld", []string{"1"}}, {"Num::IdNested", []string{"1"}}, {"Num::IdNested", []string{"1.0"}},
	{"Num::Union", []string{"(1,2)", "(2.0,3.5)"}}, {"Num::Union", []string{"null", "(1.5)"}},
	{"Num::Floor", []string{"3"}}, {"Num::Max", []string{"3"}}, {"Num::Max", []string{"1"}},
	{"Str::Concat", []string{`"ab"`, `"cé"`}}, {"Str::Concat", []string{`""`, `"\"q\"\\\t"`}}, {"Str::Lit", nil},
	{"Str::Len", []string{`"héllo"`}}, {"Str::Len", []string{`""`}},
	{"Str::Sub", []string{`"héllo"`, "2", "3"}}, {"Str::Sub", []string{`"héllo"`, "0", "2"}}, {"Str::Sub", []string{`"héllo"`, "3", "2"}},
	{"Str::Sub", []string{`"héllo"`, "2", "9"}}, {"Str::Sub", []string{`"héllo"`, "9", "8"}}, {"Str::Sub", []string{`"abc"`, "1", "3"}},
	{"Str::Sub", []string{`""`, "1", "0"}}, {"Str::Sub", []string{`"abc"`, "-1", "-2"}},
	{"Str::Less", []string{`"a"`, `"b"`}}, {"Str::Less", []string{`"b"`, `"a"`}}, {"Str::Less", []string{`"é"`, `"z"`}},
	{"Str::AtMost", []string{`"a"`, `"a"`}}, {"Str::More", []string{`"ab"`, `"a"`}}, {"Str::AtLeast", []string{`""`, `"a"`}},
	{"Str::Eq", []string{`"a"`, `"a"`}}, {"Str::Eq", []string{`"a"`, `"b"`}}, {"Str::Neq", []string{`"a"`, `"b"`}}, {"Str::Same", []string{`"a"`, `"a"`}},
	{"Str::EqNum", []string{`"3"`}},
	{"Str::IntStr", []string{"-42"}}, {"Str::NatStr", []string{"7"}}, {"Str::NatStr", []string{"-7"}},
	{"Str::RealStr", []string{"2.5"}}, {"Str::RealStr", []string{"3"}}, {"Str::RealStr", []string{"1e30"}}, {"Str::RealStr", []string{"-0.0"}},
	{"Str::BoolStr", []string{"true"}}, {"Str::StrStr", []string{`"x"`}}, {"Str::BaseStr", []string{"5"}},
	{"Str::Pick", []string{"true"}}, {"Str::Pick", []string{"false"}}, {"Str::Local", []string{`"é"`}},
	{"Str::Seq", []string{`"a,b"`}}, {"Str::Unique", []string{`"y"`}}, {"Str::Unique", []string{`"x"`}},
	{"Str::Lengths", []string{`("a", "bc,d", "")`}}, {"Str::Lengths", []string{"null"}}, {"Str::Lengths", []string{`("é")`}},
	{"Str::Has", []string{`"q"`}}, {"Str::Has", []string{`"r"`}},
	{"Str::Build", []string{`"xy"`, "0"}}, {"Str::Build", []string{`"é,"`, "600"}},
	{"Str::Names", []string{"3"}}, {"Str::Names", []string{"200"}}, {"Str::ForS", []string{`("a", "b,c")`}}, {"Str::ForS", []string{"null"}},
	{"Str::Ctrl", []string{"\"\u00a0\u00ad\u200b\U0001F600\""}},
	{"Str::Ctrl", []string{"\"\a\v\x01\x1b\x7f\u0085\u2028\ufeff\""}},
	{"Str::Seq", []string{`"` + strings.Repeat("long ", 30) + `"`}},
	{"Str::Joined", []string{`("a", "b", "c")`}}, {"Str::Joined", []string{"()"}},
	{"E::Id", []string{"Compiled::E::Color::green"}}, {"E::Id", []string{"Compiled::E::Color::blue"}}, {"E::Red", nil},
	{"E::IsRed", []string{"Compiled::E::Color::red"}}, {"E::IsRed", []string{"Compiled::E::Color::blue"}},
	{"E::NotRed", []string{"Compiled::E::Color::red"}}, {"E::NotRed", []string{"Compiled::E::Color::green"}},
	{"E::Same", []string{"Compiled::E::Color::red", "Compiled::E::Color::red"}}, {"E::Same", []string{"Compiled::E::Color::red", "Compiled::E::Color::blue"}},
	{"E::Cross", []string{"Compiled::E::Color::red"}}, {"E::VsInt", []string{"Compiled::E::Color::red"}}, {"E::VsText", []string{"Compiled::E::Color::red"}},
	{"E::Pick", []string{"true"}}, {"E::Pick", []string{"false"}},
	{"E::Add", []string{"Compiled::E::Color::red"}}, {"E::Mul", []string{"Compiled::E::Color::red", "2.0"}},
	{"E::Less", []string{"Compiled::E::Color::red", "Compiled::E::Color::blue"}}, {"E::AtLeast", []string{"Compiled::E::Color::green"}},
	{"E::Neg", []string{"Compiled::E::Color::red"}}, {"E::Text", []string{"Compiled::E::Color::blue"}},
	{"E::Seq", []string{"Compiled::E::Color::red"}}, {"E::Unique", []string{"Compiled::E::Color::blue"}}, {"E::Unique", []string{"Compiled::E::Color::red"}},
	{"E::Has", []string{"Compiled::E::Color::blue"}}, {"E::Has", []string{"Compiled::E::Color::green"}},
	{"E::Count", []string{"(Compiled::E::Color::red, Compiled::E::Color::red, Compiled::E::Color::blue)"}}, {"E::Count", []string{"()"}},
	{"E::SeqEq", []string{"(Compiled::E::Color::red, Compiled::E::Color::green)"}}, {"E::SeqEq", []string{"Compiled::E::Color::red"}},
	{"E::Reds", []string{"(Compiled::E::Color::red, Compiled::E::Color::blue, Compiled::E::Color::red)"}},
	{"Coll::Members", []string{"2", "3"}}, {"Coll::Members", []string{"5", "5"}}, {"Coll::Members", []string{"-4", "100000000000000000000"}},
	{"Coll::Reals", []string{"2.0", "2"}}, {"Coll::Reals", []string{"2.5", "3"}}, {"Coll::Reals", []string{"-0.0", "0"}},
	{"Coll::Texts", []string{`"a"`}}, {"Coll::Texts", []string{`"é"`}}, {"Coll::Texts", []string{`""`}},
	{"Coll::Flags", []string{"true"}}, {"Coll::Flags", []string{"false"}},
	{"Coll::Hues", []string{"Compiled::Coll::Hue::blue"}}, {"Coll::Hues", []string{"Compiled::Coll::Hue::red"}},
	{"Coll::Empty", []string{"0"}}, {"Coll::Empty", []string{"1"}},
	{"Coll::Nulls", []string{"0"}},
	{"Coll::Single", []string{"2"}},
	{"Coll::Bounded", []string{"2", "3"}}, {"Coll::Bounded", []string{"2", "2"}},
	{"Coll::Equal", []string{"2", "3"}}, {"Coll::Equal", []string{"2", "2"}},
	{"Coll::Membership", []string{"2", "2"}}, {"Coll::Membership", []string{"2", "3"}},
	{"Coll::Sizes", []string{"2"}}, {"Coll::Sizes", []string{"5"}},
	{"Coll::Indexed", []string{"2", "1"}}, {"Coll::Indexed", []string{"2", "4"}}, {"Coll::Indexed", []string{"2", "5"}}, {"Coll::Indexed", []string{"2", "0"}},
	{"Coll::Operations", []string{"2"}}, {"Coll::Operations", []string{"9"}},
	{"Coll::Rebuilt", []string{"2"}}, {"Coll::Rebuilt", []string{"0"}},
	{"Coll::Iterated", []string{"2"}},
	{"Coll::LocalKeeps", []string{"2"}}, {"Coll::ParameterHoldsSequence", []string{"2"}}, {"Coll::ParameterHoldsSequence", []string{"3"}}, {"Coll::FieldHoldsSequence", []string{"2"}},
	{"Coll::Chosen", []string{"2"}}, {"Coll::Chosen", []string{"0"}},
	{"Coll::Passed", []string{"2"}}, {"Coll::Passed", []string{"7"}},
	{"Coll::Subtyped", []string{"2"}},
	{"Coll::Kinds", []string{"2", "3"}}, {"Coll::Kinds", []string{"2", "2"}},
	{"Coll::UniqueKind", []string{"2"}}, {"Coll::UniqueKind", []string{"7"}},
	{"Coll::OrderedRepeats", []string{"2", "3"}}, {"Coll::OrderedRepeats", []string{"2", "2"}},
	{"Coll::NullMembers", []string{"2"}}, {"Coll::NullMembers", []string{"9"}},
	{"Coll::Looped", []string{"50"}},
	{"Coll::InheritedCalc", []string{"2"}}, {"Coll::InheritedCalc", []string{"3"}}, {"Coll::InheritedCalcSubtypeFirst", []string{"2"}}, {"Coll::InheritedCalcSame", []string{"2"}},
	{"Coll::SetIdentity", []string{"2"}}, {"Coll::SetIdentity", []string{"7"}},
	{"Coll::ListIndexed", []string{"2", "1"}}, {"Coll::ListIndexed", []string{"2", "2"}}, {"Coll::ListIndexed", []string{"2", "3"}}, {"Coll::ListIndexedEmpty", []string{"1"}},
	{"Coll::BagIndexed", []string{"2", "1"}},
	{"Coll::UninitializedKeeps", []string{"2"}}, {"Coll::UninitializedBranches", []string{"1"}}, {"Coll::UninitializedBranches", []string{"2"}},
}

// transcendental calcs call libm functions whose last bit is the library's, so the
// C target may differ from Go's math by an ulp; every other value must agree exactly.
var transcendental = map[string]bool{
	"Lib::Trig": true, "Lib::Arc": true, "Lib::Exp": true, "Lib::Log": true, "Lib::Atan2": true, "Lib::NamedLib": true,
}

// withinUlps reports whether two printed Reals are at most n float64 steps apart.
func withinUlps(a, b string, n uint64) bool {
	a, b = strings.Trim(a, "[]"), strings.Trim(b, "[]")
	x, err1 := strconv.ParseFloat(a, 64)
	y, err2 := strconv.ParseFloat(b, 64)
	if err1 != nil || err2 != nil || (x < 0) != (y < 0) {
		return false
	}
	bx, by := math.Float64bits(math.Abs(x)), math.Float64bits(math.Abs(y))
	if bx < by {
		bx, by = by, bx
	}
	return bx-by <= n
}

var objectNumber = regexp.MustCompile(`(\S+) #\d+`)

// failureClass is the part of a failure both surfaces spell the same way: the
// class of a scalar fault, else the whole message once the interpreter's
// context labels and the program's calc name are stripped.
func failureClass(calc, msg string) string {
	for _, class := range []string{"integer size limit exceeded", "arithmetic overflow", "arithmetic domain", "division by zero", "calc recursion limit exceeded", "typed by Natural", "typed by Positive", "requires Natural", "collection element limit exceeded"} {
		if strings.Contains(msg, class) {
			return class
		}
	}
	// The step-limit error is compared whole, wherever in a nested call it surfaced.
	if _, rest, ok := strings.Cut(msg, runtime.ErrStepLimitExceeded.Error()); ok {
		line, _, _ := strings.Cut(rest, "\n")
		return runtime.ErrStepLimitExceeded.Error() + line
	}
	// A compiled program names an object by its type, having no object numbers.
	msg = objectNumber.ReplaceAllString(strings.TrimSpace(msg), "$1 object")
	if _, rest, ok := strings.Cut(msg, "Compiled::"+calc+": "); ok {
		msg = rest
	}
	for again := true; again; {
		again = false
		for _, label := range []string{"evaluating the returned expression: ", "calculation body: ", "result: "} {
			if rest, ok := strings.CutPrefix(msg, label); ok {
				msg, again = rest, true
			}
		}
	}
	return msg
}

// interpreted answers a case with the interpreter: the value, or the failure.
func interpreted(t *testing.T, s *repl.Session, c compiledCase) (value, failure string) {
	t.Helper()
	v := s.RunCalc("Compiled::" + c.calc + "(" + strings.Join(c.args, ", ") + ")")
	if v.Status == repl.VerdictHolds {
		for _, line := range v.Lines {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "= "); ok {
				return rest, ""
			}
		}
		t.Fatalf("%s%v: no value in %q", c.calc, c.args, v.Lines)
	}
	return "", failureClass(c.calc, strings.Join(verdictLines(v), "\n"))
}

// argumentsSpent reports whether the interpreter's run of c failed while still
// evaluating its argument expressions.
func argumentsSpent(t *testing.T, s *repl.Session, c compiledCase) bool {
	t.Helper()
	v := s.RunCalc("Compiled::" + c.calc + "(" + strings.Join(c.args, ", ") + ")")
	return v.Status != repl.VerdictHolds && strings.Contains(strings.Join(v.Lines, "\n"), "evaluation of argument ")
}

// verdictLines is the verdict without its standing line, which no compiled program prints.
func verdictLines(v repl.Verdict) []string {
	var lines []string
	for _, line := range v.Lines {
		if !strings.HasPrefix(line, repl.StandingPrefix) {
			lines = append(lines, line)
		}
	}
	return lines
}

// compiledRun answers a case with the executable: the value, or the failure.
func compiledRun(t *testing.T, exe string, c compiledCase) (value, failure string) {
	t.Helper()
	out, err := exec.Command(exe, c.args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err == nil {
		return text, ""
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("%s %v: %v\n%s", exe, c.args, err, text)
	}
	return "", failureClass(c.calc, text)
}

// heldIntegerRefusals is the run-time refusal of a program whose Real
// parameter, given an Integer, meets an exact Rational binary64 does not hold.
var heldIntegerRefusals = map[string]string{
	"ExactHeldInteger": "unsupported: exact Rational arithmetic '*' over a value binary64 does not hold exactly",
	"ExactHeldCompare": "unsupported: '<' of an exact Rational binary64 does not hold exactly",
}

// heldIntegerRefused reports whether c is a run its program refuses as heldIntegerRefusals
// records, where the interpreter succeeds or later runs out of steps.
func heldIntegerRefused(p *codegen.Program, c compiledCase, gotFailure, wantFailure string) bool {
	want, ok := heldIntegerRefusals[c.calc]
	return ok && integerForReal(p, c.args) && strings.HasPrefix(gotFailure, want) &&
		(wantFailure == "" || strings.HasPrefix(wantFailure, "evaluation step limit exceeded"))
}

// integerForReal reports whether an argument in Integer notation is given for
// a Real-typed parameter of p, which keeps it an Integer as the interpreter does.
func integerForReal(p *codegen.Program, args []string) bool {
	for i, param := range p.Entry.Params {
		if i >= len(args) || (param.Type.Elem() != codegen.TypeReal && param.Type.Elem() != codegen.TypeNum) {
			continue
		}
		for _, tok := range strings.FieldsFunc(args[i], func(r rune) bool { return r == '(' || r == ')' || r == ',' }) {
			if tok != "null" && strings.Trim(strings.TrimLeft(tok, "+-"), "0123456789") == "" {
				return true
			}
		}
	}
	return false
}

// buildCalc compiles calc for target into exe and returns the program built:
// both targets must accept every calc of the fixture.
func buildCalc(t *testing.T, s *repl.Session, calc string, target codegen.Target, exe string) *codegen.Program {
	t.Helper()
	program, err := compileCalc(s, "Compiled::"+calc, target)
	if err != nil {
		t.Fatalf("compile %s: %v", calc, err)
	}
	if err := codegen.Build(program, target, exe); err != nil {
		t.Fatalf("build %s: %v", calc, err)
	}
	return program
}

// loadCompileFixture loads the fixture into a session with the default budgets,
// which a compiled program also defaults to.
func loadCompileFixture(t testing.TB) *repl.Session {
	t.Helper()
	data, err := os.ReadFile("testdata/compile_calcs.sysml")
	if err != nil {
		t.Fatal(err)
	}
	s := repl.NewSession()
	if errs := errorDiagnostics(s.Submit(string(data)).Diagnostics); len(errs) > 0 {
		t.Fatalf("fixture has errors: %v", errs)
	}
	return s
}

// The compiled program computes what the interpreter computes, prints it as
// the interpreter prints it, and fails where the interpreter fails.
func TestCompiledCalcsAgreeWithInterpreter(t *testing.T) {
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			t.Parallel()
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			s := loadCompileFixture(t)
			for _, c := range slices.Concat(compiledCases, quantityCases, pinInitializerCases) {
				exe, program := fixtureCalc(t, s, c.calc, target)
				wantValue, wantFailure := interpreted(t, s, c)
				gotValue, gotFailure := compiledRun(t, exe, c)
				if heldIntegerRefused(program, c, gotFailure, wantFailure) || heldQuantityRefused(c, gotFailure, wantFailure) {
					continue
				}
				if gotFailure == wantFailure && gotValue != wantValue && target == codegen.TargetC && transcendental[c.calc] && withinUlps(gotValue, wantValue, 2) {
					continue
				}
				if gotValue != wantValue || gotFailure != wantFailure {
					t.Errorf("%s(%s): compiled = (%q, %q), interpreted = (%q, %q)",
						c.calc, strings.Join(c.args, ", "), gotValue, gotFailure, wantValue, wantFailure)
				}
			}
			hypot, _ := fixtureCalc(t, s, "Hypot", target)
			for _, repeat := range []string{"0", "-1", "x", "2x", ""} {
				out, err := exec.Command(hypot, "--repeat", repeat, "3.0", "4.0").CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 2 {
					t.Errorf("--repeat %q: got %v %q, want usage and exit status 2", repeat, err, out)
				}
			}
			for _, arg := range []string{"inf", "-inf", "nan", "1x", "", "0x1p-2", "0x1.8p1", "1_000.5", " 1.5", "1.5 ", "+", ".", "1e", "1e+", "Infinity"} {
				out, err := exec.Command(hypot, arg, "4.0").CombinedOutput()
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(out), "is not a finite Real") {
					t.Errorf("Hypot(%q, 4.0): got %v %q, want not a Real and exit status 2", arg, err, out)
				}
			}
			if out, err := exec.Command(hypot, "--repeat", "3", "3.0", "4.0").Output(); err != nil || strings.TrimSpace(string(out)) != "[5.0]" {
				t.Errorf("--repeat 3: got %q, %v", out, err)
			}
		})
	}
}

// Compiled Rational functions refuse operands whose exact comparison value is
// lost, while representable operands and ordinary Real functions keep working.
func TestCompiledRationalFunctionOperands(t *testing.T) {
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			s := loadCompileFixture(t)
			for _, tc := range []struct {
				c      compiledCase
				refuse bool
			}{
				{compiledCase{"Lib::RationalAbs", []string{"-0.5"}}, false},
				{compiledCase{"Lib::RationalLocalAbs", nil}, true},
				{compiledCase{"Lib::RationalAbs", []string{"-0.50000000000000001"}}, true},
				{compiledCase{"Lib::RationalMin", []string{"0.5", "0.75"}}, false},
				{compiledCase{"Lib::RationalMin", []string{"0.49999999999999999", "0.75"}}, true},
				{compiledCase{"Lib::RationalMax", []string{"0.25", "0.5"}}, false},
				{compiledCase{"Lib::RationalMax", []string{"0.25", "0.50000000000000001"}}, true},
				{compiledCase{"Lib::RationalMax", []string{"9007199254740993", "0.5"}}, true},
			} {
				exe, _ := fixtureCalc(t, s, tc.c.calc, target)
				want, wantErr := interpreted(t, s, tc.c)
				got, gotErr := compiledRun(t, exe, tc.c)
				if wantErr != "" {
					t.Fatalf("%v: interpreter failure %s", tc.c, wantErr)
				}
				if tc.refuse {
					if !strings.Contains(gotErr, "Rational function operand binary64 does not hold exactly") {
						t.Errorf("%v: got %q, %q, want explicit refusal (interpreter %q)", tc.c, got, gotErr, want)
					}
				} else if gotErr != "" || got != want {
					t.Errorf("%v: got %q, %q, want %q", tc.c, got, gotErr, want)
				}
			}
		})
	}
}

// A String printed by the interpreter or a compiled program is a String literal
// that reads back to the same String, so a result can be given as an argument.
func TestCompiledStringResultsRoundTrip(t *testing.T) {
	texts := []string{"\u200b", "\a\v\x01\x1b\x7f", "\u0085\u00a0\u00ad\u2028\u2029\ufeff", "\U0001F600\U000E0001", "\b\t\n\f\r\"'\\"}
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			t.Parallel()
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			s := loadCompileFixture(t)
			exe := filepath.Join(t.TempDir(), "StrStr")
			buildCalc(t, s, "Str::StrStr", target, exe)
			for _, text := range texts {
				c := compiledCase{"Str::StrStr", []string{source.StringText(text)}}
				printed, failure := interpreted(t, s, c)
				if failure != "" {
					t.Fatalf("%q: interpreter failed: %s", text, failure)
				}
				// A bare result is held as a one-element sequence; its text is the element's.
				printed = strings.TrimSuffix(strings.TrimPrefix(printed, "["), "]")
				if got := source.StringValue(printed); got != text || len(lexer.InvalidEscapes(source.Span{}, printed)) > 0 {
					t.Errorf("%q printed as %s, which reads back as %q", text, printed, got)
				}
				again := compiledCase{"Str::StrStr", []string{printed}}
				for _, run := range []struct {
					name   string
					answer func() (string, string)
				}{
					{"compiled", func() (string, string) { return compiledRun(t, exe, c) }},
					{"compiled, given the printed result", func() (string, string) { return compiledRun(t, exe, again) }},
					{"interpreted, given the printed result", func() (string, string) { return interpreted(t, s, again) }},
				} {
					if value, failure := run.answer(); strings.TrimSuffix(strings.TrimPrefix(value, "["), "]") != printed || failure != "" {
						t.Errorf("%q %s = (%q, %q), want %s", text, run.name, value, failure, printed)
					}
				}
			}
		})
	}
}

// A String holding a NUL, which only a literal in the model can, prints whole
// on both targets, as the interpreter prints it.
func TestCompiledStringResultHoldsNul(t *testing.T) {
	model := "package Compiled { private import ScalarValues::*; calc def Nul { in a : String; return : String = \"x\x00\" + a + \"\x00y\"; } }"
	c := compiledCase{"Nul", []string{"\"\u200b\""}}
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			t.Parallel()
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			s := repl.NewSession()
			if errs := errorDiagnostics(s.Submit(model).Diagnostics); len(errs) > 0 {
				t.Fatalf("model has errors: %v", errs)
			}
			want, failure := interpreted(t, s, c)
			if failure != "" || want != "[\"x\x00\u200b\x00y\"]" {
				t.Fatalf("interpreted = (%q, %q)", want, failure)
			}
			exe := filepath.Join(t.TempDir(), "Nul")
			buildCalc(t, s, "Nul", target, exe)
			if got, failure := compiledRun(t, exe, c); got != want || failure != "" {
				t.Errorf("compiled = (%q, %q), want %q", got, failure, want)
			}
		})
	}
}

// The element budget charges the arguments a run holds, as the interpreter's
// charges the literals it evaluates them from; a lowered OPENSYSML_MAX_ELEMENTS
// makes that visible with small inputs. The Real copy an Integer collection
// widens to is charged too: the interpreter keeps Integers in Real slots and
// holds no copy, so at the limit the program fails where the interpreter runs,
// never the reverse.
func TestCompiledBudgetChargesInputsAndWidening(t *testing.T) {
	const limit = 10
	cases := []compiledCase{
		{"Seq::BigIn", []string{"(1,2,3,4,5,6,7,8,9,10)"}}, {"Seq::BigIn", []string{"(1,2,3,4,5,6,7,8,9,10,11)"}},
		{"Seq::LazyBig", []string{"()", "100"}}, {"Seq::LazyBig", []string{"(1)", "100"}},
		// A Domain or Range read collects a sequence of its own: 8 held plus 2 more fit, 9 plus 2 do not.
		{"Fn::SizeDomain", []string{"2", "8"}}, {"Fn::SizeDomain", []string{"2", "9"}},
		{"Fn::SizeRange", []string{"2", "8"}}, {"Fn::SizeRange", []string{"2", "9"}},
		// Two pairs are 6 elements over a domain of 2 selected from 2 (10 fit) or from 3 (11 do not).
		{"Fn::SamplePairs", []string{"2"}}, {"Fn::SamplePairs", []string{"3"}},
	}
	// 5 Integers and their 5 Reals fit the budget of 10; 6 and 6 do not.
	widened := []struct{ n, sum, want, failure string }{{"5", "[15.0]", "[15.0]", ""}, {"6", "[21.0]", "", "collection element limit exceeded"}}
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			s := loadCompileFixture(t)
			budgets := runtime.DefaultBudgets()
			budgets.MaxElements = limit
			if err := s.SetBudgets(budgets); err != nil {
				t.Fatal(err)
			}
			t.Setenv(runtime.MaxElementsEnvVar, strconv.Itoa(limit))
			dir := t.TempDir()
			exes := map[string]string{}
			for _, c := range cases {
				exe, built := exes[c.calc]
				if !built {
					exe = filepath.Join(dir, c.calc)
					buildCalc(t, s, c.calc, target, exe)
					exes[c.calc] = exe
				}
				wantValue, wantFailure := interpreted(t, s, c)
				gotValue, gotFailure := compiledRun(t, exe, c)
				if gotValue != wantValue || gotFailure != wantFailure {
					t.Errorf("%s(%s): compiled = (%q, %q), interpreted = (%q, %q)",
						c.calc, strings.Join(c.args, ", "), gotValue, gotFailure, wantValue, wantFailure)
				}
			}
			// The arguments stay charged across repeats: the second run must not find
			// room the first did not have.
			out, err := exec.Command(exes["Seq::BigIn"], "--repeat", "3", "(1,2,3,4,5,6,7,8,9,10,11)").CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "element limit exceeded") {
				t.Errorf("--repeat over budget: got %v %q, want the element limit failure", err, out)
			}
			if out, err := exec.Command(exes["Seq::BigIn"], "--repeat", "3", "(1,2,3,4,5,6,7,8,9,10)").Output(); err != nil || strings.TrimSpace(string(out)) != "[10]" {
				t.Errorf("--repeat within budget: got %q, %v", out, err)
			}
			program, err := compileCalc(s, "Compiled::Seq::BigW", target)
			if err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(dir, "BigW")
			if err := codegen.Build(program, target, exe); err != nil {
				t.Fatal(err)
			}
			for _, w := range widened {
				c := compiledCase{"Seq::BigW", []string{w.n}}
				if v, f := compiledRun(t, exe, c); v != w.want || f != w.failure {
					t.Errorf("BigW(%s): compiled = (%q, %q), want (%q, %q)", w.n, v, f, w.want, w.failure)
				}
				if v, f := interpreted(t, s, c); v != w.sum || f != "" {
					t.Errorf("BigW(%s): interpreted = (%q, %q), want (%q, \"\"): it holds no widened copy", w.n, v, f, w.sum)
				}
			}
		})
	}
}

// stepsTaken is the least step budget under which the interpreter answers c
// without exceeding it, or false when that is above limit.
func stepsTaken(t *testing.T, s *repl.Session, c compiledCase, limit int64) (int64, bool) {
	t.Helper()
	over := func(n int64) bool {
		budgets := runtime.DefaultBudgets()
		budgets.MaxSteps = n
		if err := s.SetBudgets(budgets); err != nil {
			t.Fatal(err)
		}
		_, failure := interpreted(t, s, c)
		return strings.Contains(failure, runtime.ErrStepLimitExceeded.Error())
	}
	lo, hi := int64(0), int64(1)
	for over(hi) {
		if hi >= limit {
			return 0, false
		}
		lo, hi = hi, min(2*hi, limit)
	}
	for hi-lo > 1 {
		if mid := lo + (hi-lo)/2; over(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi, true
}

// A step budget at the int64 limit still binds a compiled program: a range too
// wide for it fails with the step-limit error, and the C counter, built with
// the signed-overflow sanitizer, never overflows on the way.
func TestCompiledStepBudgetAtTheInt64Limit(t *testing.T) {
	limit := strconv.FormatInt(math.MaxInt64, 10)
	want := "evaluation step limit exceeded (" + limit + " steps; raise OPENSYSML_MAX_STEPS to allow more)"
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			s := loadCompileFixture(t)
			program, err := compileCalc(s, "Compiled::Seq::Sequence", target)
			if err != nil {
				t.Fatal(err)
			}
			exe := filepath.Join(t.TempDir(), "Sequence")
			if target == codegen.TargetC {
				buildSanitizedC(t, program, exe)
			} else if err := codegen.Build(program, target, exe); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(exe, "--repeat", "2", limit)
			cmd.Env = append(os.Environ(), runtime.MaxStepsEnvVar+"="+limit, runtime.MaxElementsEnvVar+"="+limit)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), want) || strings.Contains(string(out), "runtime error") {
				t.Errorf("Seq::Sequence(%s) under a budget of %s: %v\n%s", limit, limit, err, out)
			}
		})
	}
}

// buildSanitizedC builds program's C source into exe with the compiler's flags
// and a sanitizer that aborts on signed overflow, skipping where cc lacks one.
func buildSanitizedC(t *testing.T, program *codegen.Program, exe string) {
	t.Helper()
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler on PATH")
	}
	src, err := codegen.Source(program, codegen.TargetC)
	if err != nil {
		t.Fatal(err)
	}
	path := exe + ".c"
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	args := append(append([]string{}, codegen.CFlags...), "-fsanitize=signed-integer-overflow", "-fno-sanitize-recover=all", "-o", exe, path, "-lm")
	if out, err := exec.Command("cc", args...).CombinedOutput(); err != nil {
		t.Skipf("no signed-overflow sanitizer here: %v\n%s", err, out)
	}
}

// A compiled program spends the interpreter's steps: it answers alike at the least budget and at
// one step fewer. The interpreter's side is the same for every target, so it is found once per case.
func TestCompiledStepBudgetMatchesInterpreter(t *testing.T) {
	const limit = 1 << 20
	var targets []codegen.Target
	for _, target := range codegen.Targets() {
		if target == codegen.TargetC {
			if _, err := exec.LookPath("cc"); err != nil {
				t.Log("no C compiler on PATH: the C target is not checked")
				continue
			}
		}
		targets = append(targets, target)
	}
	type built struct {
		exe     string
		program *codegen.Program
	}
	s := loadCompileFixture(t)
	checked := 0
	for _, c := range slices.Concat(compiledCases, quantityCases) {
		programs := make([]built, len(targets))
		for i, target := range targets {
			programs[i].exe, programs[i].program = fixtureCalc(t, s, c.calc, target)
		}
		steps, ok := stepsTaken(t, s, c, limit)
		if !ok {
			continue
		}
		checked++
		for _, budget := range []int64{steps, steps - 1} {
			if budget == 0 {
				continue
			}
			budgets := runtime.DefaultBudgets()
			budgets.MaxSteps = budget
			if err := s.SetBudgets(budgets); err != nil {
				t.Fatal(err)
			}
			t.Setenv(runtime.MaxStepsEnvVar, strconv.FormatInt(budget, 10))
			wantValue, wantFailure := interpreted(t, s, c)
			if argumentsSpent(t, s, c) {
				// A compiled program is given values, not argument expressions to evaluate.
				continue
			}
			for i, target := range targets {
				gotValue, gotFailure := compiledRun(t, programs[i].exe, c)
				if heldIntegerRefused(programs[i].program, c, gotFailure, wantFailure) || heldQuantityRefused(c, gotFailure, wantFailure) {
					continue
				}
				if gotFailure == wantFailure && gotValue != wantValue && target == codegen.TargetC && transcendental[c.calc] && withinUlps(gotValue, wantValue, 2) {
					continue
				}
				if gotValue != wantValue || gotFailure != wantFailure {
					t.Errorf("%s: %s(%s) with %d steps: compiled = (%q, %q), interpreted = (%q, %q)",
						target, c.calc, strings.Join(c.args, ", "), budget, gotValue, gotFailure, wantValue, wantFailure)
				}
			}
		}
	}
	if checked < len(compiledCases)/2 {
		t.Errorf("only %d cases were checked against the step budget", checked)
	}
}

// A C loop's memory is bounded by what it keeps live, not by how many passes
// it makes: gigabytes of dead temporaries complete under a 64 MB limit.
func TestCompiledCLoopMemoryIsBounded(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler on PATH")
	}
	if out, err := exec.Command("sh", "-c", "ulimit -v 65536").CombinedOutput(); err != nil {
		t.Skipf("no address-space limit here: %v %s", err, out)
	}
	s := loadCompileFixture(t)
	dir := t.TempDir()
	for calc, arg := range map[string]string{"Churn": "50000.0", "ChurnFor": "50000", "ChurnNest": "10000.0"} {
		program, err := compileCalc(s, "Compiled::Loop::"+calc, codegen.TargetC)
		if err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, calc)
		if err := codegen.Build(program, codegen.TargetC, exe); err != nil {
			t.Fatal(err)
		}
		// The loops outrun the default step budget, which is not what is measured here.
		cmd := exec.Command("sh", "-c", `ulimit -v 65536 && exec "$0" "$1"`, exe, arg)
		cmd.Env = append(os.Environ(), runtime.MaxStepsEnvVar+"=1000000000000")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("%s(%s) under a 64 MB limit: %v\n%s", calc, arg, err, out)
		}
	}
}

// A C program frees a run's records when the next run begins, so repeated
// runs that each make a record complete under a 64 MB limit.
func TestCompiledCRecordsAreReleasedBetweenRuns(t *testing.T) {
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("no C compiler on PATH")
	}
	if out, err := exec.Command("sh", "-c", "ulimit -v 65536").CombinedOutput(); err != nil {
		t.Skipf("no address-space limit here: %v %s", err, out)
	}
	s := loadCompileFixture(t)
	program, err := compileCalc(s, "Compiled::Rec::Read", codegen.TargetC)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "Read")
	if err := codegen.Build(program, codegen.TargetC, exe); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", "-c", `ulimit -v 65536 && exec "$0" --repeat 3000000 1.5`, exe).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "[1.5]" {
		t.Errorf("Read(1.5) repeated 3000000 times under a 64 MB limit: %v\n%s", err, out)
	}
}

// A calc outside the subset is refused with the reason, never compiled wrong.
func TestCompileRefusesWhatItCannotCompile(t *testing.T) {
	s := loadCompileFixture(t)
	for _, tc := range []struct{ calc, reason string }{
		{"Defaulted", "default value"},
		{"OutOnly", "`out`"},
		{"RealToNatural", "requires Integer arguments"},
		{"Refined", "members of its own"},
		{"DynamicIntPow", "non-literal Integer exponent"},
		{"Narrowed", "a Real bound to x, which is Integer"},
		{"RecordParam", "parameter p takes a Refused::Point, a record, which a program cannot take on its command line"},
		{"RationalParam", "type ScalarValues::Rational is not Integer, Real, Boolean, String or an enumeration"},
		{"ExactProduct", "exact Rational arithmetic '*' over a value binary64 does not hold exactly"},
		{"ExactPower", "'**' of an exact Rational by an Integer exponent"},
		{"ExactCompare", "'<' of an exact Rational binary64 does not hold exactly"},
		{"NegativePowerExact", "exact Rational arithmetic '*' over a value binary64 does not hold exactly"},
		{"BeyondCompare", "literal 1e400 is outside the Real range"},
		{"Extent", "operator 'all'"},
		{"SelectNonBoolean", "select whose body yields Integer, not a Boolean"},
		{"CollectNull", "collect whose body yields null"},
		{"CalcParam", "parameter f binds a function value, which a program cannot take on its command line"},
		{"FunctionAsValue", "a function bound at argument for parameter \"a\", which holds Real"},
		{"ValueAsFunction", "a, a Real, where a function value is expected"},
		{"MixedArity", "a Real bound at argument for parameter \"n\", which holds Integer"},
		{"WrongArity", "Refused::Add2 takes 2 arguments, 1 given"},
		{"WrongName", "Refused::Sq2 has no parameter v"},
		{"UnrelatedTyped", `in calc Refused::UnrelatedTyped: argument for parameter "f": cannot bind the function value Refused::Sq2 to a parameter typed by Compiled::Fn::Sq`},
		{"LibraryTyped", "cannot bind the function value RealFunctions::sqrt to a parameter typed by Compiled::Fn::Sq"},
		{"GeneralForSub", "cannot bind the function value Compiled::Fn::Sq to a parameter typed by Compiled::Fn::SubSq"},
		{"ForwardedUnrelated", "cannot bind the function value Refused::Sq2 to a parameter typed by Compiled::Fn::Sq"},
		{"IntegerNullRange", "a Real[0..*] at result, which holds Integer[0..*]"},
		{"OuterClosure", "a calc declared in the body of Refused::BodyClosure, read from the body of Refused::OuterClosure"},
		{"ObjectClosure", "reference to twice, which is not a parameter, body-local attribute or compiled library constant"},
		{"ObjectCalc", "a calc owned by Refused::Scaler, whose function value closes over that object"},
		{"ReceiverQualified", "an invocation of a function value with a receiver (`x->f()`)"},
		{"ForeignQualified", "in calc Compiled::Fn::ApplyQual::f: an `in calc` parameter invoked outside the body of the calc declaring it"},
		{"SampleArity", "Sample of Refused::Add2, which does not take one value argument"},
		{"SampledValue", "s, a SampledFunction, where a value is expected"},
		{"SampledEscapes", "type SampledFunctions::SampledFunction is not Integer, Real, Boolean, String or an enumeration"},
		{"UnevaluatedFunction", "ControlFunctions::collect binds its arguments unevaluated and cannot be read as a value"},
		{"SetParam", "type Collections::Set holds elements of any type; a compiled collection is a definition specializing it that redefines `elements` with the type they have"},
		{"SetElements", "type Collections::Set holds elements of any type"},
		{"SetLocal", "type Collections::Set holds elements of any type"},
		{"SetUntyped", "type Refused::AnySet does not type its elements; redefine `elements` with the type they have"},
		{"SetOfRecords", "PointSet.elements, a set of records, which enumerates its objects by their numbers"},
		{"UniqueRecords", "PointList.elements, a unique collection of records, whose uniqueness violation names an object by its number"},
		{"MapKind", "type Refused::IntMap specializes Collections::Map, a collection that has no native layout"},
		{"ArrayKind", "type Refused::Grid specializes Collections::Array, a collection that has no native layout"},
		{"SetAndRecord", "type Refused::Mixed specializes Refused::Point, whose features a compiled record does not inherit"},
		{"SetArgument", "parameter s takes a Refused::IntSet, a record, which a program cannot take on its command line"},
		{"SetResult", "result: a Refused::IntSet, a record, which a program cannot print"},
		{"CollectionIndex", "library function CollectionFunctions::# is not compiled"},
		{"SubsetLocal", "attribute ys redefines or subsets a feature, inheriting a shape it does not state"},
		{"MetaCast", "a `meta` cast, whose metaobject reflects a model element and has no native representation"},
	} {
		_, err := compileCalc(s, "Refused::"+tc.calc, codegen.TargetGo)
		if err == nil {
			t.Errorf("%s: compiled, want a refusal mentioning %q", tc.calc, tc.reason)
			continue
		}
		if !errors.Is(err, codegen.ErrUnsupported) {
			t.Errorf("%s: %v is not an ErrUnsupported", tc.calc, err)
		}
		if !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: %v does not mention %q", tc.calc, err, tc.reason)
		}
	}
	if _, err := compileCalc(s, "Compiled::Nowhere", codegen.TargetGo); err == nil {
		t.Error("an unknown calc compiled")
	}
}

// A call several visible declarations fit equally is refused, naming them,
// as the checker and the interpreter report it.
func TestCompileRefusesAmbiguousCall(t *testing.T) {
	s := repl.NewSession()
	s.Submit(`package Amb {
		private import ScalarValues::*;
		package Overloads {
			calc def pick { in x : Integer; return : Integer = 1; }
			calc def pick { in x : Integer; return : Integer = 2; }
		}
		private import Overloads::*;
		calc def Pick { in n : Integer; return : Integer = pick(n); }
	}`)
	_, err := compileCalc(s, "Amb::Pick", codegen.TargetGo)
	if !errors.Is(err, codegen.ErrUnsupported) {
		t.Fatalf("got %v, want an ErrUnsupported refusal", err)
	}
	for _, want := range []string{"ambiguous", "Amb::Overloads::pick", "Amb::Overloads::pick"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not mention %q", err, want)
		}
	}
}

// A call binding one parameter by name twice is refused by the type checker;
// the native target declines it rather than binding the later value.
func TestCompileRefusesAParameterBoundTwice(t *testing.T) {
	s := repl.NewSession()
	res := s.Submit(`package Twice {
		private import ScalarValues::*;
		calc def Add { in a : Integer; in b : Integer; return : Integer = a + b; }
		calc def Dup { in x : Integer; return : Integer = Add(a = x, a = 1, b = 2); }
	}`)
	errs := errorDiagnostics(res.Diagnostics)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, `Add binds parameter "a" twice`) {
		t.Fatalf("diagnostics = %v, want Add binds parameter \"a\" twice", errs)
	}
	_, err := compileCalc(s, "Twice::Dup", codegen.TargetGo)
	if !errors.Is(err, codegen.ErrUnsupported) || !strings.Contains(err.Error(), "binds parameter a twice") {
		t.Fatalf("compileCalc(Twice::Dup) = %v, want an ErrUnsupported naming the parameter", err)
	}
}

// The generated source is deterministic and names the calc it came from.
func TestCompiledSourceNamesTheCalc(t *testing.T) {
	s := loadCompileFixture(t)
	for _, target := range codegen.Targets() {
		program, err := compileCalc(s, "Compiled::Hypot", target)
		if err != nil {
			t.Fatal(err)
		}
		src, err := codegen.Source(program, target)
		if err != nil {
			t.Fatal(err)
		}
		again, _ := codegen.Source(program, target)
		if string(src) != string(again) {
			t.Errorf("%s: two renderings differ", target)
		}
		if !strings.Contains(string(src), "Compiled::Hypot") {
			t.Errorf("%s: source does not name Compiled::Hypot", target)
		}
	}
}

func TestCompiledConditionalBoundReal(t *testing.T) {
	s := repl.NewSession()
	s.Submit(`package Compiled {
		private import ScalarValues::*;
		calc def BindLit {
			in flag : Boolean;
			attribute x : Real = if flag ? 0.1 else 0.2;
			return : Boolean = x == 0.1;
		}
		calc def BindQuot {
			in flag : Boolean;
			in n : Integer;
			attribute x : Real = if flag ? n / 3 else 0.2;
			return : Boolean = x == 1 / 3;
		}
		calc def CmpCond {
			in flag : Boolean;
			attribute x : Real = 0.1;
			return : Boolean = x == (if flag ? 0.1 else 0.2);
		}
		calc def CmpCondLeft {
			in flag : Boolean;
			attribute x : Real = 0.1;
			return : Boolean = (if flag ? 0.1 else 0.2) == x;
		}
	}`)
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			for _, tc := range []compiledCase{
				{"BindLit", []string{"true"}},
				{"BindLit", []string{"false"}},
				{"BindQuot", []string{"true", "1"}},
				{"BindQuot", []string{"false", "1"}},
				{"CmpCond", []string{"true"}},
				{"CmpCond", []string{"false"}},
				{"CmpCondLeft", []string{"true"}},
				{"CmpCondLeft", []string{"false"}},
			} {
				exe, _ := fixtureCalc(t, s, tc.calc, target)
				want, wantErr := interpreted(t, s, tc)
				got, gotErr := compiledRun(t, exe, tc)
				if wantErr != "" || gotErr != "" || got != want {
					t.Errorf("%v: got (%q, %q), want (%q, %q)", tc, got, gotErr, want, wantErr)
				}
			}
		})
	}
}

func TestCompiledUniqueExactNumbers(t *testing.T) {
	s := repl.NewSession()
	s.Submit(`package Compiled {
		private import ScalarValues::*;
		calc def DistinctBound {
			attribute a : Real = 0.99999999999999999;
			attribute b : Integer = 1;
			attribute xs : Real[0..*] = (a, b);
			return : Integer = SequenceFunctions::size(xs);
		}
		calc def DistinctDecimals {
			attribute a : Real = 0.1;
			attribute b : Real = 0.10000000000000001;
			attribute xs : Real[0..*] = (a, b);
			return : Integer = SequenceFunctions::size(xs);
		}
		calc def DuplicateLargeInt {
			in n : Integer;
			attribute q : Real = n / 1;
			attribute xs : Real[0..*] = (n, q);
			return : Integer = SequenceFunctions::size(xs);
		}
	}`)
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			for _, tc := range []struct {
				c   compiledCase
				dup bool
			}{
				{compiledCase{"DistinctBound", nil}, false},
				{compiledCase{"DistinctDecimals", nil}, false},
				{compiledCase{"DuplicateLargeInt", []string{"9007199254740993"}}, true},
			} {
				exe, _ := fixtureCalc(t, s, tc.c.calc, target)
				want, wantErr := interpreted(t, s, tc.c)
				got, gotErr := compiledRun(t, exe, tc.c)
				if tc.dup {
					if wantErr == "" || !strings.Contains(gotErr, "uniqueness violation") {
						t.Errorf("%v: got (%q, %q), want uniqueness violation (interpreter %q, %q)", tc.c, got, gotErr, want, wantErr)
					}
				} else if wantErr != "" || gotErr != "" || got != want {
					t.Errorf("%v: got (%q, %q), want (%q, %q)", tc.c, got, gotErr, want, wantErr)
				}
			}
		})
	}
}

func TestCompiledNumericalExactFunctionOperands(t *testing.T) {
	s := repl.NewSession()
	s.Submit(`package Compiled {
		private import ScalarValues::*;
		calc def NumMax {
			in n : Integer;
			in k : Real;
			return : Boolean = NumericalFunctions::max(n, RealFunctions::sqrt(k)) == n;
		}
		calc def NumMin {
			in n : Integer;
			in k : Real;
			return : Boolean = NumericalFunctions::min(n, RealFunctions::sqrt(k)) == n;
		}
		calc def NumAbs {
			in x : Real;
			return : Real = NumericalFunctions::abs(x);
		}
		calc def NestedRealAbsLit {
			return : Real = NumericalFunctions::abs(RealFunctions::abs(0.1));
		}
		calc def NestedRealAbsInt {
			in n : Integer;
			return : Real = NumericalFunctions::abs(RealFunctions::abs(n));
		}
		calc def MixedMaxChainedSum {
			return : Real = NumericalFunctions::max(2, 0.0) + 1.0 + 1.0;
		}
		calc def MixedMaxChainedParamSum {
			in n : Integer;
			return : Real = NumericalFunctions::max(n, 0.0) + 1.0 + 1.0;
		}
		calc def BigLitMax {
			in x : Real;
			return : Real = NumericalFunctions::max(9007199254740993, x);
		}
		calc def BigLitCondMax {
			in takeInt : Boolean;
			in i : Integer;
			in r : Real;
			return : Boolean = NumericalFunctions::max(9007199254740993, if takeInt ? i else r) == 9007199254740993;
		}
		calc def NumMaxDec {
			in x : Real;
			in y : Real;
			return : Boolean = NumericalFunctions::max(x, y) == 0.3;
		}
		calc def NumMinDec {
			in x : Real;
			in y : Real;
			return : Boolean = NumericalFunctions::min(x, y) == 0.3;
		}
		calc def MixedZeroSqrtDec {
			return : Boolean = NumericalFunctions::max(0.0, RealFunctions::sqrt(0.09)) == 0.3;
		}
		calc def MixedIntSqrtDec {
			in n : Integer;
			in k : Real;
			return : Boolean = NumericalFunctions::max(n, RealFunctions::sqrt(k)) == 0.1;
		}
		calc def CondExactDecAbs {
			in flag : Boolean;
			return : Boolean = NumericalFunctions::abs(if flag ? 0.1 else 1) == 0.1;
		}
		calc def CondExactDecMax {
			in flag : Boolean;
			return : Boolean = NumericalFunctions::max(if flag ? 0.1 else 1, 0) == 0.1;
		}
		calc def CondExactDecRealAbs {
			in flag : Boolean;
			in x : Real;
			return : Boolean = NumericalFunctions::abs(if flag ? 0.1 else x) == 0.1;
		}
		calc def IntMaxDec {
			in x : Integer;
			return : Boolean = NumericalFunctions::max(x, 0.3) == x;
		}
		calc def IntMinDec {
			in x : Integer;
			return : Boolean = NumericalFunctions::min(x, 0.3) == x;
		}
		calc def RealMaxZeroBound {
			in x : Real;
			return : Boolean = NumericalFunctions::max(0, x) == 0.3;
		}
		calc def BoundRealMinOne {
			in x : Real;
			attribute y : Real = x;
			return : Boolean = NumericalFunctions::min(1, y) == 0.3;
		}
		calc def ConstMaxIntDec {
			return : Boolean = NumericalFunctions::max(1, 0.3) == 1;
		}
		calc def ConstMinIntDec {
			return : Boolean = NumericalFunctions::min(0, 0.3) == 0;
		}
		calc def ConstMaxDecWins {
			return : Boolean = NumericalFunctions::max(0, 0.3) == 0.3;
		}
		calc def ConstAbsNegDec {
			return : Boolean = NumericalFunctions::abs(-0.3) == 0.3;
		}
		calc def IntMinNearOne {
			in x : Integer;
			return : Boolean = NumericalFunctions::min(x, 0.99999999999999999) == 1;
		}
		calc def IntMaxNearOne {
			in x : Integer;
			return : Boolean = NumericalFunctions::max(x, 1.0000000000000001) == 1;
		}
		calc def CondExactDecAbsAdd {
			in flag : Boolean;
			return : Boolean = NumericalFunctions::abs(if flag ? 0.1 else 1) + 0.2 == 0.3;
		}
		calc def TwoCondMax {
			in a : Boolean;
			in b : Boolean;
			return : Boolean = NumericalFunctions::max(if a ? 0.1 else 1, if b ? 0.2 else 2) == 0.2;
		}
		calc def CondMaxDecFirst {
			in flag : Boolean;
			return : Boolean = NumericalFunctions::max(0.3, if flag ? 0.1 else 1) > 0;
		}
		calc def CondMaxDecSecond {
			in flag : Boolean;
			return : Boolean = NumericalFunctions::max(if flag ? 0.1 else 1, 0.3) > 0;
		}
		calc def CondMinDecFirst {
			in flag : Boolean;
			return : Boolean = NumericalFunctions::min(0.3, if flag ? 0.1 else 1) > 0;
		}
		calc def CondMinDecSecond {
			in flag : Boolean;
			return : Boolean = NumericalFunctions::min(if flag ? 0.1 else 1, 0.3) > 0;
		}
		calc def CondQuotIdent {
			in f : Boolean;
			in n : Integer;
			in d : Integer;
			return : Boolean = (if f ? n / d else 1) === n / d;
		}
		calc def CondQuotEq {
			in f : Boolean;
			in n : Integer;
			in d : Integer;
			return : Boolean = (if f ? n / d else 1) == n / d;
		}
		calc def CondDecGtZero {
			in f : Boolean;
			return : Boolean = (if f ? 0.1 else 1) > 0;
		}
		calc def CondDecEq {
			in f : Boolean;
			return : Boolean = (if f ? 0.1 else 1) == 0.1;
		}
		calc def CondDecAddEq {
			in f : Boolean;
			return : Boolean = (if f ? 0.1 else 1) + 0.2 == 0.3;
		}
		calc def FoldedOffset {
			return : Integer = RealFunctions::floor((if true ? 0.3 else 0.2) + 0.00000000000000001);
		}
		calc def TimesOne {
			in x : Integer;
			return : Integer = RealFunctions::floor((NumericalFunctions::max(x, 0.3) - 0.00000000000000001) * 1.0);
		}
		calc def OneTimes {
			in x : Integer;
			return : Integer = RealFunctions::floor(1.0 * (NumericalFunctions::max(x, 0.3) - 0.00000000000000001));
		}
		calc def OverOne {
			in x : Integer;
			return : Integer = RealFunctions::floor((NumericalFunctions::max(x, 0.3) - 0.00000000000000001) / 1.0);
		}
		calc def OneOver {
			in x : Integer;
			return : Integer = RealFunctions::floor(1.0 / (NumericalFunctions::max(x, 0.3) - 0.00000000000000001));
		}
		calc def ShiftAfter {
			in x : Integer;
			return : Integer = RealFunctions::floor((NumericalFunctions::max(x, 0.3) - 0.00000000000000001) + 2.0);
		}
		calc def ShiftBefore {
			in x : Integer;
			return : Integer = RealFunctions::floor(2.0 + (NumericalFunctions::max(x, 0.3) - 0.00000000000000001));
		}
		calc def ShiftSubtract {
			in x : Integer;
			return : Integer = RealFunctions::floor((NumericalFunctions::max(x, 0.3) - 0.00000000000000001) - 2.0);
		}
		calc def ScaleAfter {
			in x : Integer;
			return : Integer = RealFunctions::floor((NumericalFunctions::max(x, 0.3) - 0.00000000000000001) * 2.0);
		}
		calc def ReverseSubtract {
			in x : Integer;
			return : Integer = RealFunctions::floor(2.0 - (NumericalFunctions::max(x, 0.3) - 0.00000000000000001));
		}
		calc def IntegerWinner {
			in x : Real;
			return : Integer = RealFunctions::floor(NumericalFunctions::max(x, 0.3) - 0.00000000000000001);
		}
		calc def NegatedBound {
			in x : Real;
			return : Integer = RealFunctions::floor(-NumericalFunctions::max(x, 1.00000000000000001));
		}
		calc def BoundText {
			in x : Real;
			return : String = RealFunctions::ToString(NumericalFunctions::max(x, 0.99999999999999999));
		}
		calc def ShiftedMinimum {
			in x : Real;
			return : Integer = RealFunctions::floor(NumericalFunctions::min(0.3, x) + 0.99999999999999999);
		}
		calc def FloorMaxDec {
			in x : Real;
			return : Integer = RealFunctions::floor(NumericalFunctions::max(RealFunctions::sqrt(x), 0.99999999999999999));
		}
		calc def RoundMinDec {
			in x : Real;
			return : Integer = RealFunctions::round(NumericalFunctions::min(RealFunctions::sqrt(x), 1.49999999999999999));
		}
		calc def RealMaxDec {
			in x : Real;
			return : Real = NumericalFunctions::max(x, 0.3);
		}
		calc def DecMinReal {
			in x : Real;
			return : Real = NumericalFunctions::min(0.3, x);
		}
		calc def FloorDecMaxReal {
			in x : Real;
			return : Integer = RealFunctions::floor(NumericalFunctions::max(0.99999999999999999, x));
		}
		calc def RoundRealMinDec {
			in x : Real;
			return : Integer = RealFunctions::round(NumericalFunctions::min(x, 1.49999999999999999));
		}
		calc def SqrtMaxDec {
			in x : Real;
			return : Real = NumericalFunctions::max(RealFunctions::sqrt(x), 0.3);
		}
		calc def SqrtMinDec {
			in x : Real;
			return : Real = NumericalFunctions::min(RealFunctions::sqrt(x), 0.3);
		}
		calc def FloorRevAddMax {
			in x : Integer;
			return : Integer = RealFunctions::floor(0.1 + NumericalFunctions::max(x, 0.3));
		}
		calc def FloorRevSubMax {
			in x : Integer;
			return : Integer = RealFunctions::floor(0.1 - NumericalFunctions::max(x, 0.3));
		}
		calc def FloorMaxSubTiny {
			in x : Integer;
			return : Integer = RealFunctions::floor(NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625);
		}
		calc def FloorTinySubMax {
			in x : Integer;
			return : Integer = RealFunctions::floor(0.000000000000000055511151231257827021181583404541015625 - NumericalFunctions::max(x, 0.3));
		}
		calc def RoundMaxAddHalfMinusTiny {
			in x : Integer;
			return : Integer = RealFunctions::round(NumericalFunctions::max(x, 0.3) + 0.499999999999999944488848768742172978818416595458984375);
		}
		calc def RoundHalfMinusTinyAddMax {
			in x : Integer;
			return : Integer = RealFunctions::round(0.499999999999999944488848768742172978818416595458984375 + NumericalFunctions::max(x, 0.3));
		}
		calc def RoundMinSubHalfMinusTiny {
			in x : Integer;
			return : Integer = RealFunctions::round(NumericalFunctions::min(x, 0.3) - 0.499999999999999944488848768742172978818416595458984375);
		}
		calc def RoundMaxAddHalf {
			in x : Integer;
			return : Integer = RealFunctions::round(NumericalFunctions::max(x, 0.3) + 0.5);
		}
		calc def RoundMinSubHalf {
			in x : Integer;
			return : Integer = RealFunctions::round(NumericalFunctions::min(x, 0.3) - 0.5);
		}
		calc def RoundMaxAddNearHalf {
			in x : Integer;
			return : Integer = RealFunctions::round(NumericalFunctions::max(x, 0.3) + 0.49999999999999999);
		}
		calc def RoundNearHalfAddMax {
			in x : Integer;
			return : Integer = RealFunctions::round(0.49999999999999999 + NumericalFunctions::max(x, 0.3));
		}
		calc def RoundMaxSubOverHalf {
			in x : Integer;
			return : Integer = RealFunctions::round(NumericalFunctions::max(x, 0.3) - 0.50000000000000001);
		}
		calc def FloorHalfInt {
			in x : Integer;
			return : Integer = RealFunctions::floor((x % 100) * 0.5);
		}
		calc def RoundHalfInt {
			in x : Integer;
			return : Integer = RealFunctions::round((x % 100) * 0.5);
		}
		calc def FloorXSubTiny { in x : Integer; return : Integer = RealFunctions::floor(x - 0.000000000000000055511151231257827021181583404541015625); }
		calc def FloorModSubTiny { in x : Integer; return : Integer = RealFunctions::floor((x % 100) - 0.000000000000000055511151231257827021181583404541015625); }
		calc def FloorRealSubTiny { in x : Real; return : Integer = RealFunctions::floor(x - 0.000000000000000055511151231257827021181583404541015625); }
		calc def RoundRealAddHalfSubTiny { in x : Real; return : Integer = RealFunctions::round(x + 0.499999999999999944488848768742172978818416595458984375); }
		calc def CondFloorHalf { in x : Integer; return : Integer = RealFunctions::floor(if x > 0 ? (x % 100) * 0.5 else 0.3); }
		calc def CondRoundHalf { in x : Integer; return : Integer = RealFunctions::round(if x > 0 ? (x % 100) * 0.5 else 0.3); }
		calc def CondTextHalf { in x : Integer; return : String = BaseFunctions::ToString(if x > 0 ? (x % 100) * 0.5 else 0.3); }
	}`)
	for _, target := range codegen.Targets() {
		t.Run(string(target), func(t *testing.T) {
			if target == codegen.TargetC {
				if _, err := exec.LookPath("cc"); err != nil {
					t.Skip("no C compiler on PATH")
				}
			}
			for _, tc := range []struct {
				c      compiledCase
				refuse bool
			}{
				{compiledCase{"NumMax", []string{"5", "1.0"}}, false},
				{compiledCase{"NumMax", []string{"9007199254740993", "1.0"}}, true},
				{compiledCase{"NumMin", []string{"-9007199254740993", "1.0"}}, true},
				{compiledCase{"NumAbs", []string{"-0.5"}}, false},
				{compiledCase{"NumAbs", []string{"-0.50000000000000001"}}, false},
				{compiledCase{"NestedRealAbsLit", nil}, false},
				{compiledCase{"NestedRealAbsInt", []string{"9007199254740993"}}, false},
				{compiledCase{"MixedMaxChainedSum", nil}, false},
				{compiledCase{"MixedMaxChainedParamSum", []string{"2"}}, false},
				{compiledCase{"MixedMaxChainedParamSum", []string{"9007199254740994"}}, true},
				{compiledCase{"BigLitMax", []string{"5"}}, false},
				{compiledCase{"BigLitMax", []string{"0.5"}}, true},
				{compiledCase{"BigLitCondMax", []string{"true", "5", "0.5"}}, false},
				{compiledCase{"BigLitCondMax", []string{"false", "5", "0.5"}}, true},
				{compiledCase{"NumMaxDec", []string{"0.3", "0.1"}}, false},
				{compiledCase{"NumMinDec", []string{"0.3", "0.5"}}, false},
				{compiledCase{"MixedZeroSqrtDec", nil}, false},
				{compiledCase{"MixedIntSqrtDec", []string{"0", "0.01"}}, false},
				{compiledCase{"CondExactDecAbs", []string{"false"}}, false},
				{compiledCase{"CondExactDecAbs", []string{"true"}}, false},
				{compiledCase{"CondExactDecMax", []string{"false"}}, false},
				{compiledCase{"CondExactDecMax", []string{"true"}}, false},
				{compiledCase{"CondExactDecRealAbs", []string{"false", "0.1"}}, false},
				{compiledCase{"CondExactDecRealAbs", []string{"true", "0.1"}}, false},
				{compiledCase{"IntMaxDec", []string{"0"}}, false},
				{compiledCase{"IntMaxDec", []string{"1"}}, false},
				{compiledCase{"IntMaxDec", []string{"9007199254740993"}}, true},
				{compiledCase{"IntMinDec", []string{"0"}}, false},
				{compiledCase{"IntMinDec", []string{"1"}}, false},
				{compiledCase{"RealMaxZeroBound", []string{"0.3"}}, false},
				{compiledCase{"BoundRealMinOne", []string{"0.3"}}, false},
				{compiledCase{"ConstMaxIntDec", nil}, false},
				{compiledCase{"ConstMinIntDec", nil}, false},
				{compiledCase{"ConstMaxDecWins", nil}, false},
				{compiledCase{"ConstAbsNegDec", nil}, false},
				{compiledCase{"IntMinNearOne", []string{"2"}}, false},
				{compiledCase{"IntMinNearOne", []string{"0"}}, false},
				{compiledCase{"IntMaxNearOne", []string{"0"}}, false},
				{compiledCase{"IntMaxNearOne", []string{"2"}}, false},
				{compiledCase{"CondExactDecAbsAdd", []string{"true"}}, false},
				{compiledCase{"TwoCondMax", []string{"true", "true"}}, false},
				{compiledCase{"TwoCondMax", []string{"true", "false"}}, false},
				{compiledCase{"TwoCondMax", []string{"false", "true"}}, false},
				{compiledCase{"TwoCondMax", []string{"false", "false"}}, false},
				{compiledCase{"CondMaxDecFirst", []string{"true"}}, false},
				{compiledCase{"CondMaxDecFirst", []string{"false"}}, false},
				{compiledCase{"CondMaxDecSecond", []string{"true"}}, false},
				{compiledCase{"CondMaxDecSecond", []string{"false"}}, false},
				{compiledCase{"CondMinDecFirst", []string{"true"}}, false},
				{compiledCase{"CondMinDecFirst", []string{"false"}}, false},
				{compiledCase{"CondMinDecSecond", []string{"true"}}, false},
				{compiledCase{"CondMinDecSecond", []string{"false"}}, false},
				{compiledCase{"CondQuotIdent", []string{"true", "1", "3"}}, false},
				{compiledCase{"CondQuotIdent", []string{"false", "1", "3"}}, false},
				{compiledCase{"CondQuotEq", []string{"true", "1", "3"}}, false},
				{compiledCase{"CondQuotEq", []string{"false", "1", "3"}}, false},
				{compiledCase{"CondDecGtZero", []string{"true"}}, false},
				{compiledCase{"CondDecGtZero", []string{"false"}}, false},
				{compiledCase{"TimesOne", []string{"2"}}, false},
				{compiledCase{"OneTimes", []string{"2"}}, false},
				{compiledCase{"OverOne", []string{"2"}}, false},
				{compiledCase{"OneOver", []string{"2"}}, true},
				{compiledCase{"ShiftAfter", []string{"1"}}, false},
				{compiledCase{"ShiftBefore", []string{"1"}}, false},
				{compiledCase{"ShiftSubtract", []string{"1"}}, false},
				{compiledCase{"ScaleAfter", []string{"1"}}, true},
				{compiledCase{"ReverseSubtract", []string{"1"}}, true},
				{compiledCase{"IntegerWinner", []string{"1"}}, false},
				{compiledCase{"IntegerWinner", []string{"1.0"}}, false},
				{compiledCase{"IntegerWinner", []string{"0"}}, false},
				{compiledCase{"NegatedBound", []string{"0.0"}}, false},
				{compiledCase{"NegatedBound", []string{"2.0"}}, false},
				{compiledCase{"BoundText", []string{"0.0"}}, false},
				{compiledCase{"BoundText", []string{"2.0"}}, false},
				{compiledCase{"ShiftedMinimum", []string{"-1"}}, false},
				{compiledCase{"ShiftedMinimum", []string{"-1.0"}}, false},
				{compiledCase{"ShiftedMinimum", []string{"2"}}, false},
				{compiledCase{"FloorMaxDec", []string{"0.0"}}, false},
				{compiledCase{"FloorMaxDec", []string{"4.0"}}, false},
				{compiledCase{"RoundMinDec", []string{"4.0"}}, false},
				{compiledCase{"RoundMinDec", []string{"0.0"}}, false},
				{compiledCase{"RealMaxDec", []string{"0.0"}}, false},
				{compiledCase{"RealMaxDec", []string{"0.5"}}, false},
				{compiledCase{"RealMaxDec", []string{"1"}}, false},
				{compiledCase{"DecMinReal", []string{"1.0"}}, false},
				{compiledCase{"DecMinReal", []string{"0.0"}}, false},
				{compiledCase{"DecMinReal", []string{"0"}}, false},
				{compiledCase{"FloorDecMaxReal", []string{"0.0"}}, false},
				{compiledCase{"FloorDecMaxReal", []string{"1.0"}}, false},
				{compiledCase{"FloorDecMaxReal", []string{"2"}}, false},
				{compiledCase{"RoundRealMinDec", []string{"2.0"}}, false},
				{compiledCase{"RoundRealMinDec", []string{"1.0"}}, false},
				{compiledCase{"RoundRealMinDec", []string{"0"}}, false},
				{compiledCase{"SqrtMaxDec", []string{"1.0"}}, false},
				{compiledCase{"SqrtMaxDec", []string{"0.0"}}, false},
				{compiledCase{"SqrtMaxDec", []string{"0.09"}}, false},
				{compiledCase{"SqrtMinDec", []string{"1.0"}}, false},
				{compiledCase{"SqrtMinDec", []string{"0.0"}}, false},
				{compiledCase{"SqrtMinDec", []string{"0.09"}}, false},
				{compiledCase{"FloorRevAddMax", []string{"2"}}, false},
				{compiledCase{"FloorRevAddMax", []string{"0"}}, false},
				{compiledCase{"FloorRevSubMax", []string{"2"}}, false},
				{compiledCase{"FloorRevSubMax", []string{"0"}}, false},
				{compiledCase{"FloorMaxSubTiny", []string{"2"}}, false},
				{compiledCase{"FloorMaxSubTiny", []string{"0"}}, false},
				{compiledCase{"FloorTinySubMax", []string{"2"}}, false},
				{compiledCase{"FloorTinySubMax", []string{"0"}}, false},
				{compiledCase{"RoundMaxAddHalfMinusTiny", []string{"2"}}, false},
				{compiledCase{"RoundMaxAddHalfMinusTiny", []string{"0"}}, false},
				{compiledCase{"RoundHalfMinusTinyAddMax", []string{"2"}}, false},
				{compiledCase{"RoundHalfMinusTinyAddMax", []string{"0"}}, false},
				{compiledCase{"RoundMinSubHalfMinusTiny", []string{"-2"}}, false},
				{compiledCase{"RoundMinSubHalfMinusTiny", []string{"-1"}}, false},
				{compiledCase{"RoundMinSubHalfMinusTiny", []string{"2"}}, false},
				{compiledCase{"RoundMaxAddHalf", []string{"2"}}, false},
				{compiledCase{"RoundMaxAddHalf", []string{"0"}}, false},
				{compiledCase{"RoundMinSubHalf", []string{"-1"}}, false},
				{compiledCase{"RoundMinSubHalf", []string{"0"}}, false},
				{compiledCase{"RoundMaxAddNearHalf", []string{"2"}}, false},
				{compiledCase{"RoundMaxAddNearHalf", []string{"0"}}, false},
				{compiledCase{"RoundNearHalfAddMax", []string{"2"}}, false},
				{compiledCase{"RoundMaxSubOverHalf", []string{"2"}}, false},
				{compiledCase{"FloorHalfInt", []string{"5"}}, false},
				{compiledCase{"RoundHalfInt", []string{"5"}}, false},
				{compiledCase{"RoundHalfInt", []string{"-5"}}, false},
				{compiledCase{"FloorXSubTiny", []string{"1"}}, false},
				{compiledCase{"FloorModSubTiny", []string{"1"}}, false},
				{compiledCase{"FloorRealSubTiny", []string{"1"}}, false},
				{compiledCase{"FloorRealSubTiny", []string{"1.0"}}, false},
				{compiledCase{"RoundRealAddHalfSubTiny", []string{"2"}}, false},
				{compiledCase{"CondFloorHalf", []string{"3"}}, false},
				{compiledCase{"CondFloorHalf", []string{"0"}}, false},
				{compiledCase{"CondRoundHalf", []string{"3"}}, false},
				{compiledCase{"CondRoundHalf", []string{"0"}}, false},
				{compiledCase{"CondTextHalf", []string{"3"}}, false},
				{compiledCase{"CondTextHalf", []string{"0"}}, false},
			} {
				exe, _ := fixtureCalc(t, s, tc.c.calc, target)
				want, wantErr := interpreted(t, s, tc.c)
				got, gotErr := compiledRun(t, exe, tc.c)
				if wantErr != "" {
					t.Fatalf("%v: interpreter failure %s", tc.c, wantErr)
				}
				if tc.refuse {
					if !strings.Contains(gotErr, "binary64 does not hold") {
						t.Errorf("%v: got (%q, %q), want explicit refusal (interpreter %q)", tc.c, got, gotErr, want)
					}
				} else if gotErr != "" || got != want {
					t.Errorf("%v: got (%q, %q), want %q", tc.c, got, gotErr, want)
				}
			}
			// Step-budget parity for split conditional decimal comparison, equality, arithmetic, and abs/min/max.
			for _, sc := range []compiledCase{
				{"FoldedOffset", nil},
				{"TimesOne", []string{"2"}},
				{"OneTimes", []string{"2"}},
				{"OverOne", []string{"2"}},
				{"CondDecGtZero", []string{"true"}},
				{"CondDecGtZero", []string{"false"}},
				{"CondDecEq", []string{"true"}},
				{"CondDecEq", []string{"false"}},
				{"CondDecAddEq", []string{"true"}},
				{"CondDecAddEq", []string{"false"}},
				{"CondExactDecAbs", []string{"true"}},
				{"CondExactDecAbs", []string{"false"}},
				{"CondMaxDecFirst", []string{"true"}},
				{"CondMaxDecFirst", []string{"false"}},
				{"CondMinDecFirst", []string{"true"}},
				{"CondMinDecFirst", []string{"false"}},
				{"FloorRevAddMax", []string{"2"}},
				{"FloorRevSubMax", []string{"2"}},
				{"FloorMaxSubTiny", []string{"2"}},
				{"FloorTinySubMax", []string{"2"}},
				{"RoundMaxAddHalfMinusTiny", []string{"2"}},
				{"RoundHalfMinusTinyAddMax", []string{"2"}},
				{"RoundMinSubHalfMinusTiny", []string{"-2"}},
				{"RoundMinSubHalfMinusTiny", []string{"-1"}},
				{"RoundMaxAddHalf", []string{"2"}},
				{"RoundMinSubHalf", []string{"-1"}},
				{"RoundMaxAddNearHalf", []string{"2"}},
				{"RoundNearHalfAddMax", []string{"2"}},
				{"RoundMaxSubOverHalf", []string{"2"}},
				{"FloorXSubTiny", []string{"1"}},
				{"FloorModSubTiny", []string{"1"}},
				{"FloorRealSubTiny", []string{"1"}},
				{"RoundRealAddHalfSubTiny", []string{"2"}},
				{"CondFloorHalf", []string{"3"}},
				{"CondRoundHalf", []string{"3"}},
				{"CondTextHalf", []string{"3"}},
			} {
				exe, _ := fixtureCalc(t, s, sc.calc, target)
				steps, ok := stepsTaken(t, s, sc, 1<<20)
				if !ok {
					t.Fatalf("%v: stepsTaken failed", sc)
				}
				for _, budget := range []int64{steps, steps - 1} {
					budgets := runtime.DefaultBudgets()
					budgets.MaxSteps = budget
					if err := s.SetBudgets(budgets); err != nil {
						t.Fatal(err)
					}
					t.Setenv(runtime.MaxStepsEnvVar, strconv.FormatInt(budget, 10))
					wantV, wantE := interpreted(t, s, sc)
					gotV, gotE := compiledRun(t, exe, sc)
					if gotV != wantV || gotE != wantE {
						t.Errorf("%v with %d steps: compiled = (%q, %q), interpreted = (%q, %q)", sc, budget, gotV, gotE, wantV, wantE)
					}
				}
				if err := s.SetBudgets(runtime.DefaultBudgets()); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv(runtime.MaxStepsEnvVar, strconv.FormatInt(runtime.DefaultBudgets().MaxSteps, 10))
			// The offset needs 115 bits at x=2. Adding two needs another bit.
			for _, name := range []string{"TimesOne", "OneTimes", "OverOne", "ShiftAfter", "ShiftBefore", "ShiftSubtract"} {
				exe, _ := fixtureCalc(t, s, name, target)
				for _, input := range []string{"0", "2"} {
					c := compiledCase{name, []string{input}}
					for _, bits := range []int64{64, 111, 112, 114, 115, 116} {
						b := runtime.DefaultBudgets()
						b.MaxIntegerBits = bits
						if err := s.SetBudgets(b); err != nil {
							t.Fatal(err)
						}
						t.Setenv(runtime.MaxIntegerBitsEnvVar, strconv.FormatInt(bits, 10))
						want, we := interpreted(t, s, c)
						got, ge := compiledRun(t, exe, c)
						if got != want || ge != we {
							t.Errorf("%v at %d bits: got (%q, %q), want (%q, %q)", c, bits, got, ge, want, we)
						}
					}
				}
			}
			if err := s.SetBudgets(runtime.DefaultBudgets()); err != nil {
				t.Fatal(err)
			}
			t.Setenv(runtime.MaxIntegerBitsEnvVar, strconv.FormatInt(runtime.DefaultMaxIntegerBits, 10))
			// Real-shaped x + 1.0 against decimal constant refuses at compile time, as on develop.
			rs := repl.NewSession()
			rs.Submit(`package RefusedSum {
				private import ScalarValues::*;
				calc def MaxSum {
					in x : Integer;
					return : Boolean = NumericalFunctions::max(x + 1.0, 9007199254740992.5) == 9007199254740992.5;
				}
				calc def RoundMaxMul {
					in x : Integer;
					return : Integer = RealFunctions::round(NumericalFunctions::max(x, 0.3) * 0.499999999999999944488848768742172978818416595458984375);
				}
				calc def TextMaxSubTiny {
					in x : Integer;
					return : String = RealFunctions::ToString(NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625);
				}
				calc def FloorNegMaxSubTiny {
					in x : Integer;
					return : Integer = RealFunctions::floor(-NumericalFunctions::max(x, 0.3) - 0.000000000000000055511151231257827021181583404541015625);
				}
			}`)
			for _, name := range []string{"MaxSum", "RoundMaxMul", "TextMaxSubTiny", "FloorNegMaxSubTiny"} {
				if _, err := compileCalc(rs, "RefusedSum::"+name, target); !errors.Is(err, codegen.ErrUnsupported) {
					t.Errorf("%s: err=%v, want compile-time ErrUnsupported refusal", name, err)
				}
			}
		})
	}
}
