package ReturnParameterPrefix {
	item def I;
	calc def Referenced { return ref attribute s : ScalarValues::Integer; }
	calc def Directed { return out attribute s : ScalarValues::Integer; }
	calc def Occurring { return event occurrence c : I; }
	calc def Ordered { return out derived abstract constant ref item s : I; }
	protected calc def Visible { private return ref item s : I; }
}
