package Model {
    part def System {
        part original : Receiver;
        part alternate : Receiver;
        part box : Container;
        connection wire connect original.input to box.inner.input;
    }
    part def Receiver {
        port input : Interface;
    }
    port def Interface;
    part def Container {
        part inner : Receiver;
    }
}
