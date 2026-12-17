// The entry, do and exit actions of an inherited state name actions by
// reference; a performer redefining them performs the redefining actions.
package test {
    private import ScalarValues::*;
    part def Base {
        attribute entered : String := "none";
        attribute doing : String := "none";
        attribute exited : String := "none";
        action onEntry {
            assign entered := "base";
        }
        action onDo {
            assign doing := "base";
        }
        action onExit {
            assign exited := "base";
        }
        state machine {
            entry; then working;
            state working {
                entry onEntry;
                do onDo;
                exit onExit;
            }
            state finished;
            transition first working then finished;
        }
    }
    part redefining : Base {
        action :>> onEntry {
            assign entered := "redefined";
        }
        action :>> onDo {
            assign doing := "redefined";
        }
        action :>> onExit {
            assign exited := "redefined";
        }
    }
    part inheriting : Base;
}
