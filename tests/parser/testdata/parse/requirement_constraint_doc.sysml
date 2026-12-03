package P {
    requirement r {
        assume constraint c2 {
            doc /*other constraint text*/
        }
        require constraint r1 {
            doc /*required constraint text*/
            comment note /*a named comment*/
            comment about r /*a comment about the requirement*/
            assert constraint inner {
                doc /*nested constraint text*/
                comment /*an anonymous comment*/
                true
            }
        }
        assume constraint {
            doc /*anonymous assumption*/
            true
        }
        constraint c4 {
            doc /*plain constraint doc*/
            comment plain /*a plain constraint's comment*/
        }
    }
}
