package runtime

import (
	"errors"
	"reflect"
	"slices"
	"testing"
)

const portIdentitySource = `package test {
	private import ScalarValues::*;
	item def Ping;
	port def PingOut { out item ping : Ping; }
	part def Device {
		port rx : ~PingOut;
		attribute count : Integer = 1;
	}
	part def Host {
		part device : Device;
		part spare : Device;
		ref part current : Device = device;
	}
}`

// portIdentityHost is a host holding two devices, and the identity of the port each receives on,
// with the walk of device.rx the one kept.
func portIdentityHost(t *testing.T) (ctx *Context, host *Instance, device, spare int64) {
	t.Helper()
	ctx, host, err := instantiateWithLibraries(t, portIdentitySource, "test::Host")
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if device, err = ctx.portInstanceID(host, "device.rx"); err != nil || device == 0 {
		t.Fatalf("device.rx = %d, %v, want a port object", device, err)
	}
	if spare, err = ctx.portInstanceID(host, "spare.rx"); err != nil || spare == 0 || spare == device {
		t.Fatalf("spare.rx = %d, %v, want a port object other than #%d", spare, err, device)
	}
	// The spare's first read was a write, which dropped the walk before it.
	if again, err := ctx.portInstanceID(host, "device.rx"); err != nil || again != device {
		t.Fatalf("device.rx asked again = %d, %v, want #%d", again, err, device)
	}
	return ctx, host, device, spare
}

// walkOf is the walk a path's kept identity was told by, 0 where none is kept.
func walkOf(ctx *Context, holder *Instance, port string) uintptr {
	if ctx.portIdentities.writes != ctx.writes {
		return 0
	}
	known, ok := ctx.portIdentities.named[portPath{holder: holder, port: port}]
	if !ok {
		return 0
	}
	return reflect.ValueOf(known.steps).Pointer()
}

// A path that named a port object is not walked again while nothing is written,
// and the reads of the walk are still reported to whatever records them.
func TestPortIdentityKeptUntilAWrite(t *testing.T) {
	ctx, host, device, _ := portIdentityHost(t)
	first := walkOf(ctx, host, "device.rx")
	if first == 0 {
		t.Fatal("the walk of device.rx was not kept")
	}
	reads := ctx.beginChangeRead()
	again, err := ctx.portInstanceID(host, "device.rx")
	read := reads()
	if err != nil || again != device {
		t.Fatalf("device.rx asked again = %d, %v, want #%d", again, err, device)
	}
	if walkOf(ctx, host, "device.rx") != first {
		t.Fatal("device.rx was walked again with nothing written")
	}
	held := ctx.instances[host.FeatureValues["device"].Value.Instance]
	if want := []*FeatureValue{host.FeatureValues["device"], held.FeatureValues["rx"]}; !slices.Equal(read, want) {
		t.Fatalf("the kept walk reported %d reads, want device then rx", len(read))
	}

	if err := held.SetFeatureValue(ctx, "count", constInt(2)); err != nil {
		t.Fatalf("write count: %v", err)
	}
	if walkOf(ctx, host, "device.rx") != 0 {
		t.Fatal("a write left the walk of device.rx kept")
	}
	if again, err := ctx.portInstanceID(host, "device.rx"); err != nil || again != device {
		t.Fatalf("device.rx after a write = %d, %v, want #%d", again, err, device)
	}
}

// A path through a reference names the port of the object the reference holds now.
func TestPortIdentityFollowsARewrittenReference(t *testing.T) {
	ctx, host, device, spare := portIdentityHost(t)
	if got, err := ctx.portInstanceID(host, "current.rx"); err != nil || got != device {
		t.Fatalf("current.rx = %d, %v, want the device's #%d", got, err, device)
	}
	if err := host.SetFeatureValue(ctx, "current", host.FeatureValues["spare"].Value); err != nil {
		t.Fatalf("write current: %v", err)
	}
	if got, err := ctx.portInstanceID(host, "current.rx"); err != nil || got != spare {
		t.Fatalf("current.rx after the write = %d, %v, want the spare's #%d", got, err, spare)
	}
}

// A kept identity does not answer for an object destroyed since: the read is refused as it is unkept.
func TestPortIdentityNotKeptPastDestruction(t *testing.T) {
	ctx, host, _, _ := portIdentityHost(t)
	if _, err := ctx.portInstanceID(host, "device.rx"); err != nil {
		t.Fatalf("device.rx: %v", err)
	}
	if err := ctx.destroy(ctx.instances[host.FeatureValues["device"].Value.Instance]); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if got, err := ctx.portInstanceID(host, "device.rx"); !errors.Is(err, errOccurrenceDestroyed) {
		t.Fatalf("device.rx of a destroyed device = %d, %v, want %v", got, err, errOccurrenceDestroyed)
	}
}

// A path naming no port object is asked each time: nothing is kept for it.
func TestPortIdentityOfNoPortNotKept(t *testing.T) {
	ctx, host, _, _ := portIdentityHost(t)
	for _, path := range []string{"device", "device.count", "device.missing", "missing.rx"} {
		if got, err := ctx.portInstanceID(host, path); err != nil || got != 0 {
			t.Errorf("%s = %d, %v, want no port object", path, got, err)
		}
		if walkOf(ctx, host, path) != 0 {
			t.Errorf("the walk of %s was kept", path)
		}
	}
}

// A rollback that restores nothing leaves what was read standing; one that restores a write does not.
func TestRollbackCountsAWriteOnlyWhenItRestores(t *testing.T) {
	ctx, host, device, _ := portIdentityHost(t)
	first := walkOf(ctx, host, "device.rx")
	_, rollback := ctx.beginJournal()
	rollback()
	if walkOf(ctx, host, "device.rx") != first {
		t.Fatal("a rollback that restored nothing dropped the walk of device.rx")
	}

	_, rollback = ctx.beginJournal()
	if err := host.SetFeatureValue(ctx, "device", host.FeatureValues["spare"].Value); err != nil {
		t.Fatalf("write device: %v", err)
	}
	wrote := ctx.writes
	rollback()
	if ctx.writes == wrote {
		t.Fatal("a rollback that restored a write counted none")
	}
	if got, err := ctx.portInstanceID(host, "device.rx"); err != nil || got != device {
		t.Fatalf("device.rx after the rollback = %d, %v, want #%d", got, err, device)
	}
}
