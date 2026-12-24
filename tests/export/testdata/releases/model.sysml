package ReleaseFixture {
    doc /* A model each release writes as a graph for the next to read. */

    attribute def Mass;

    part def Engine {
        attribute mass : Mass;
    }

    part def Wheel;

    part def Vehicle {
        attribute mass : Mass;
        part engine : Engine;
        part wheels : Wheel[4];
    }

    part vehicle : Vehicle {
        part redefines engine;
    }
}
