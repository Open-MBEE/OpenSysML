package ConjugateViews {
	part def Product {
		port def Plug {
			in item current;
		}
		port def Socket;
		part board {
			port inlet : ~Plug;
		}
	}

	view interconnection {
		filter @SysML::PartDefinition or @SysML::PortDefinition;
		expose Product::**;
		render Views::asInterconnectionDiagram;
	}
	view unfiltered {
		expose Product::**;
		render Views::asInterconnectionDiagram;
	}
	view clause {
		expose Product::**[@SysML::PortDefinition];
		render Views::asInterconnectionDiagram;
	}
	view tree {
		expose Product::**;
		render Views::asTreeDiagram;
	}
	view noRender {
		expose Product::**;
	}
	view wildcard {
		expose Product::Plug::*;
		render Views::asTreeDiagram;
	}
	view table {
		expose Product::**;
		render Views::asElementTable;
	}
	view specialized :> tree;
	view nestedTree {
		render Views::asTreeDiagram;
		view inner {
			expose Product::**;
		}
	}
	view nestedTable {
		expose Product;
		render Views::asElementTable;
		view inner {
			expose Product::**;
		}
	}

	view onlyImplied {
		expose Product::Socket::*;
		render Views::asTreeDiagram;
	}
	view named {
		expose Product::**;
		expose Product::Plug::'~Plug';
		render Views::asTreeDiagram;
	}
	view namedInherited :> named;
}
