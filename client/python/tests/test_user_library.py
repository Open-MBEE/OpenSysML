"""Compare a shared user library to the same sources sent with a project."""

import json

from opensysml import Connection
from opensysml.conversion import Projection


def test_shared_library_matches_combined_parse(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENSYSML_SERVICE", raising=False)
    monkeypatch.delenv("OPENSYSML_USER_LIBRARY_PATH", raising=False)
    library = ("lib.sysml", """library package Lib {
        part def Motor {
            doc /* Motor rating. */
            attribute rating : ScalarValues::Integer = 12;
        }
    }""")
    project = ("project.sysml", """package P {
        private import Lib::*;
        part motor : Motor;
        assert constraint positive { motor.rating > 0 }
    }""")
    (tmp_path / library[0]).write_text(library[1], encoding="utf-8")
    with Connection() as plain, Connection(user_library_path=tmp_path) as shared:
        assert shared.server_info().user_library_configured
        assert not plain.server_info().user_library_configured
        assert not shared.diagnostics(user_library=True)
        reference = plain.parse_sources([library, project])
        actual = shared.parse_sources([project])
        assert not reference.diagnostics and not actual.diagnostics
        for inherited in (False, True):
            for include in (False, True):
                def members(model):
                    return [m.id for m in model.get("P::motor").children(
                        inherited=inherited, library=include
                    )]
                assert members(actual) == members(reference)
        for model in (actual, reference):
            assert model.eval("rating", subject="P::motor") == 12
            assert model.verify_constraint("P::positive").holds
        projection = Projection(qualified_names=["P::motor"])
        expected = json.loads(reference.convert("api-json", projection=projection).content)
        assert expected
        assert json.loads(actual.convert("api-json", projection=projection).content) == expected
