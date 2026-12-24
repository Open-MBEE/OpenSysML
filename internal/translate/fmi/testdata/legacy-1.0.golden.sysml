// Imported from legacy-1.0.fmu (FMI 1.0, co-simulation, model identifier legacy_cs)
package Legacy {
	private import ScalarValues::*;
	private import AnalysisTooling::*;

	calc def Legacy {
		doc /* An old model. */
		metadata ToolExecution {
			toolName = "fmi";
			uri = "file:///opt/fmus/legacy-1.0.fmu";
		}
		// parameters and inputs of the model, in document order
		in x : Real[1] = 2.0 { @ToolVariable { name = "x"; } }
		// the simulation experiment
		in startTime : Real[1] = 0.0 { @ToolVariable { name = "fmi:startTime"; } }
		in stopTime : Real[1] = 1.0 { @ToolVariable { name = "fmi:stopTime"; } }
		// outputs at stopTime
		return y : Real[1] { @ToolVariable { name = "y"; } }
	}
}
