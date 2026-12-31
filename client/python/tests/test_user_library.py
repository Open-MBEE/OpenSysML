"""Compare a shared user library to the same sources sent with a project."""

import json

import opensysml
import pytest
from opensysml import AuthenticationError, Connection
from opensysml.conversion import Projection
from opensysml.connection import TOKEN_ENV


def test_shared_library_matches_combined_parse(tmp_path, monkeypatch):
    monkeypatch.delenv("OPENSYSML_SERVICE", raising=False)
    monkeypatch.delenv("OPENSYSML_USER_LIBRARY_PATH", raising=False)
    monkeypatch.setenv(TOKEN_ENV, "parent-process-token")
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
    with Connection() as plain, Connection(user_library_path=tmp_path) as shared, Connection(
        user_library_path=tmp_path
    ) as shared_again:
        assert plain._private.token is None
        assert shared._private is shared_again._private
        private_token = shared._private.token
        assert private_token
        assert private_token != "parent-process-token"
        assert shared.server_info().user_library_configured
        assert not plain.server_info().user_library_configured
        assert not shared.diagnostics(user_library=True)
        monkeypatch.delenv(TOKEN_ENV)
        with opensysml.connect(shared._address) as unauthenticated:
            with pytest.raises(AuthenticationError):
                unauthenticated.server_info()
        with opensysml.connect(shared._address, token="wrong-token") as wrong:
            with pytest.raises(AuthenticationError):
                wrong.server_info()
        with opensysml.connect(shared._address, token="parent-process-token") as parent_token:
            with pytest.raises(AuthenticationError):
                parent_token.server_info()
        with opensysml.connect(shared._address, token=private_token) as authorized:
            assert authorized.server_info().user_library_configured
        reference = plain.parse_sources([library, project])
        actual = shared.parse_sources([project])
        assert not reference.diagnostics
        assert not actual.diagnostics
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
