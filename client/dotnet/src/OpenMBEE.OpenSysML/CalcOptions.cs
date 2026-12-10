namespace OpenMBEE.OpenSysML;

/// <summary>
/// How <see cref="Model.CalcAsync"/> invokes a calculation: the engine the calculation is put to. An engine the
/// service does not know is refused by the service with <see cref="StatusCode.InvalidArgument"/>.
/// </summary>
public sealed class CalcOptions
{
    /// <summary>The engine the service chooses.</summary>
    public static CalcOptions Default { get; } = new();

    /// <summary>
    /// The engine the calculation is put to, as <see cref="VerifyOptions.Engine"/> names one; null leaves the choice to
    /// the service. Naming one needs <see cref="Capabilities.Engines"/>, and <c>explore</c> also <see cref="Capabilities.ScheduleExplore"/>.
    /// </summary>
    public string? Engine { get; init; }

    /// <summary>
    /// The unit system computed quantities are reported in (<c>sysml -unit-system</c>): <c>si</c> or
    /// <c>us-customary</c>; null reports them as computed. Needs <see cref="Capabilities.UnitSystem"/>.
    /// </summary>
    public string? UnitSystem { get; init; }
}
