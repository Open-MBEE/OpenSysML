function test_held_instances_live()
%TEST_HELD_INSTANCES_LIVE Fetch an existing object and read its usage path.

    if isempty(getenv('OPENSYSML_SERVICE'))
        fprintf('held instances: skipped (OPENSYSML_SERVICE unset)\n');
        return;
    end
    conn = opensysml.connect();
    [~, name] = fileparts(tempname);
    model = opensysml.parseSource(conn, ['package Garage { part def Wheel; ' ...
        'part def Car { part wheels : Wheel[2]; } part car : Car; }'], 'name', [name '-car.sysml']);
    assert(model.ok());
    car = model.instantiate('Garage::car');
    fetched = model.getInstance(car.id);
    assert_equal(fetched.id, car.id, 'fetch by exact instance id');
    byObject = model.getInstance(car);
    assert(car.generation ~= 0, 'a held instance answers its population generation');
    assert(byObject.generation == car.generation, 'a fetch answers the same population generation');
    assert_equal(byObject.id, car.id, 'fetch by decoded object');
    byName = model.getInstance('Garage::car');
    assert_equal(byName.id, car.id, 'fetch by root name');
    assert_equal(byName.complete, true, 'uncut graph');
    assert(isempty(byName.cutoffs));
    wheels = fetched.feature_values('wheels');
    wheel = model.getInstance('Garage::car.wheels[2]');
    assert_equal(wheel.id, wheels{2}.id, 'fetch by indexed usage path');
    assert(~isfield(wheel, 'reached_by'));
    assert_equal(wheels{2}.reached_by.path, 'wheels[2]', 'graph reach path');
    assert_equal(wheels{2}.reached_by.instance_id, car.id, 'graph holding instance');
    result = model.instancePaths(opensysml.instanceRef(wheel.id));
    assert_equal(result.truncated, false, 'finite paths');
    assert_equal(numel(result.paths), 1, 'one path');
    path = result.paths{1};
    assert_equal(path.root_instance_id, car.id, 'path root id');
    assert_equal(path.root_symbol_id, 'Garage::car', 'path root label');
    assert_equal(path.path, 'wheels[2]', 'path text');
    assert_equal(path.steps{1}.feature_symbol_id, 'Garage::Car::wheels', 'step feature');
    assert_equal(path.steps{1}.index, 2, 'step index');
    assert_equal(path.steps{1}.instance_id, wheel.id, 'step instance');
    roots = model.instancePaths(opensysml.objectRef('path', 'Garage::car'));
    assert(isempty(roots.paths{1}.steps));

    other = opensysml.parseSource(conn, 'package Other { part def Truck; part truck : Truck; }', ...
        'name', [name '-truck.sysml']);
    truck = other.instantiate('Other::truck');
    assert_equal(truck.id, car.id, 'independent populations allocate the same root id');
    byId = other.getInstance(car.id);
    assert_equal(byId.type_symbol_id, truck.type_symbol_id, 'bare IDs belong to the target model');
    assert_error(@() other.getInstance(car), 'opensysml:argument', 'foreign object fetch');
    assert_error(@() other.instancePaths(car), 'opensysml:argument', 'foreign object paths');
    assert_error(@() other.getInstance(wheels{2}), 'opensysml:argument', 'foreign nested object');
    ownPaths = model.instancePaths(wheels{2});
    assert(ownPaths.generation == car.generation, 'paths answer the population generation');
    assert_equal(ownPaths.paths{1}.path, 'wheels[2]', 'nested object keeps model provenance');

    tanks = opensysml.parseSource(conn, ['package Tanks { private import ScalarValues::Real; ' ...
        'part def Tank { attribute volume : Real default := 5.0; ' ...
        'constraint positive { volume > 0.0 } } ' ...
        'part def FullTank :> Tank; part full : FullTank; ' ...
        'part drained : Tank { attribute :>> volume = -1.0; } }'], 'name', [name '-tanks.sysml']);
    drained = tanks.instantiate('Tanks::drained');
    verdict = tanks.verifyConstraint('Tanks::Tank::positive');
    assert_equal(verdict.instanceId, drained.id, 'verification uses the held tank');
    verified = verdict.instances(sprintf('%d', verdict.instanceId));
    assert_equal(verified.id, drained.id, 'verification reports the held tank in its graph');
    assert_error(@() tanks.getInstance(verified), 'opensysml:argument', 'verification has no wire provenance');
    transientVerdict = tanks.verifyConstraint('Tanks::Tank::positive', 'subject', 'Tanks::full');
    transient = transientVerdict.instances(sprintf('%d', transientVerdict.instanceId));
    assert_equal(transient.id, drained.id, 'request-local and held IDs can collide');
    assert(~strcmp(transient.type_symbol_id, drained.type_symbol_id), 'the colliding objects differ');
    byId = tanks.getInstance(transient.id);
    assert_equal(byId.type_symbol_id, drained.type_symbol_id, 'explicit IDs address the held population');
    assert_error(@() tanks.getInstance(transient), 'opensysml:argument', 'request-local object fetch');
    assert_error(@() tanks.instancePaths(transient), 'opensysml:argument', 'request-local object paths');
end
