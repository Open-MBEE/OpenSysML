using Google.Protobuf;
using OpenMBEE.OpenSysML.Internal.Mapping;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

[Trait(Category.Name, Category.Unit)]
public sealed class DiagnosticTests
{
    [Fact]
    public void MapsAndRendersFixesInOrder()
    {
        var wire = new Wire.Diagnostic
        {
            Severity = "warning",
            Message = "declare a type",
            Fixes =
            {
                new Wire.DiagnosticFix
                {
                    Title = "Declare a type",
                    Preferred = true,
                    Edits =
                    {
                        new Wire.DiagnosticEdit
                        {
                            Span = new Wire.Span { File = "a.sysml", StartLine = 2, StartCol = 5, EndLine = 2, EndCol = 5 },
                            NewText = " : Vehicle",
                        },
                        new Wire.DiagnosticEdit { NewText = ";" },
                    },
                },
                new Wire.DiagnosticFix { Title = "Alternative" },
            },
        };

        var diagnostic = ModelWire.Diagnostic(wire);

        Assert.Collection(diagnostic.Fixes,
            fix =>
            {
                Assert.Equal("Declare a type", fix.Title);
                Assert.True(fix.Preferred);
                Assert.Collection(fix.Edits,
                    edit =>
                    {
                        Assert.Equal(new SourceSpan("a.sysml", 2, 5, 2, 5), edit.Span);
                        Assert.Equal(" : Vehicle", edit.NewText);
                    },
                    edit =>
                    {
                        Assert.Null(edit.Span);
                        Assert.Equal(";", edit.NewText);
                    });
            },
            fix =>
            {
                Assert.Equal("Alternative", fix.Title);
                Assert.False(fix.Preferred);
                Assert.Empty(fix.Edits);
            });
        Assert.Equal(wire, Conformance.Rendering.Diagnostic(diagnostic));
    }

    [Fact]
    public void AnOlderServerWithoutFixesGivesAnEmptyList()
    {
        var legacy = new Wire.Diagnostic { Severity = "error", Message = "invalid model" };
        var diagnostic = ModelWire.Diagnostic(Wire.Diagnostic.Parser.ParseFrom(legacy.ToByteArray()));

        Assert.Empty(diagnostic.Fixes);
        Assert.Equal("error: invalid model", diagnostic.ToString());
    }
}
