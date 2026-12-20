package Model {
    part def System {
        part original : Receiver;
        part alternate : Receiver;
        part box : Container;
        /* not migrated: Connector 'wire' — the nested connector end's property path names _missing, which is not in the document */
    }
    part def Receiver {
        port input : Interface;
    }
    port def Interface;
    part def Container {
        part inner : Receiver;
    }
}
