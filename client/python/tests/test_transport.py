"""Reaching a service over TLS and over the Connect protocol, with protobuf or JSON bodies."""

import base64
import datetime
import gzip
import http.server
import json
import os
import socket
import subprocess
import threading
import time
import traceback
import warnings
from unittest.mock import patch

import grpc
import pytest

import opensysml
from opensysml import (
    AuthenticationError,
    ConnectionError,
    InsecureTokenWarning,
    ModelNotFoundError,
    ServiceError,
    ServiceTimeoutError,
    UnsupportedOperationError,
)
from opensysml.capabilities import CAPABILITY_ENGINES_EXTERNAL
from opensysml.connection import CHANNEL_OPTIONS, Connection, named_service, open_channel, service_address
from opensysml.errors import result_view_of, translate_rpc_errors
from opensysml.proto import sysml_pb2
from opensysml.transport import (
    ConnectCallError,
    ConnectClient,
    ServiceAddress,
    parse_service_url,
)
from tests.service_gate import service_binary


class TestServiceURL:
    def test_a_url_without_a_port_takes_its_schemes(self):
        assert parse_service_url("https://sysml.example.com") == ServiceAddress("https", "sysml.example.com", 443)
        assert parse_service_url("http://sysml.example.com/") == ServiceAddress("http", "sysml.example.com", 80)

    def test_a_url_names_its_own_port(self):
        assert parse_service_url("https://sysml.example.com:8443") == ServiceAddress("https", "sysml.example.com", 8443)
        assert parse_service_url("HTTP://localhost:50051", 50051).port == 50051

    def test_a_port_given_beside_a_url_without_one_is_used(self):
        assert parse_service_url("https://sysml.example.com", 9443).port == 9443

    def test_a_bracketed_ipv6_host_keeps_its_brackets(self):
        address = parse_service_url("https://[::1]:9443")
        assert (address.host, address.target, address.loopback) == ("[::1]", "[::1]:9443", True)

    @pytest.mark.parametrize("url", [
        "https://sysml.example.com/api",
        "https://sysml.example.com:443?x=1",
        "https://sysml.example.com#top",
        "https://user:secret@sysml.example.com",
    ])
    def test_a_url_naming_more_than_a_service_is_refused(self, url):
        with pytest.raises(ValueError, match="more than a service"):
            parse_service_url(url)

    def test_a_refused_url_does_not_repeat_its_user_information(self):
        with pytest.raises(ValueError) as caught:
            parse_service_url("https://user:hunter2@sysml.example.com")
        assert "hunter2" not in str(caught.value)
        assert "user" not in str(caught.value).replace("user information", "")

    @pytest.mark.parametrize("url", [
        "https://user:hunter2@sysml.example.com\uff1a443",
        "https://user:hunter2\uff20sysml.example.com",
        "https://user:hunter2@[::1",
        "https://user:pass/hunter2@sysml.example.com",
        "ftp://user:hunter2@sysml.example.com",
    ])
    def test_a_malformed_url_does_not_repeat_its_user_information(self, url):
        with pytest.raises(ValueError, match="user information") as caught:
            parse_service_url(url)
        assert "hunter2" not in "".join(traceback.format_exception(None, caught.value, None))

    @pytest.mark.parametrize("url", ["https://sysml.example.com\uff1a443", "https://[::1"])
    def test_a_malformed_url_is_refused(self, url):
        with pytest.raises(ValueError, match="not a URL this client can read"):
            parse_service_url(url)

    def test_a_bare_ipv6_host_is_bracketed(self):
        address = service_address("::1", 9000)
        assert (address.host, address.target, address.url) == ("[::1]", "[::1]:9000", "http://[::1]:9000")
        assert parse_service_url(address.url) == address
        assert service_address("[::1]:9000") == address

    def test_a_disagreeing_port_is_refused(self):
        with pytest.raises(ValueError, match="different ports"):
            parse_service_url("https://sysml.example.com:8443", 9443)

    def test_an_unreadable_port_is_refused(self):
        with pytest.raises(ValueError, match="no port"):
            parse_service_url("https://sysml.example.com:https")

    def test_no_host_is_refused(self):
        with pytest.raises(ValueError, match="no host"):
            parse_service_url("https://:443")

    def test_a_plain_address_is_cleartext(self):
        assert named_service("localhost:50123") == ServiceAddress("http", "localhost", 50123)

    def test_the_environment_may_name_an_https_service(self, monkeypatch):
        monkeypatch.setenv("OPENSYSML_SERVICE", "https://sysml.example.com")
        assert named_service("localhost") == ServiceAddress("https", "sysml.example.com", 443)

    @pytest.mark.parametrize("host,loopback", [
        ("localhost", True), ("127.0.0.2", True), ("[::1]", True),
        ("10.0.0.5", False), ("sysml.example.com", False),
    ])
    def test_loopback_is_this_machine_alone(self, host, loopback):
        assert ServiceAddress("http", host, 1).loopback is loopback


class TestConnectionOptions:
    def _connect(self, *args, **kwargs):
        with patch('grpc.insecure_channel') as insecure, patch('grpc.secure_channel') as secure, \
                patch('opensysml.proto.sysml_pb2_grpc.SysMLServiceStub'):
            conn = Connection(*args, auto_start=False, **kwargs)
        return conn, insecure, secure

    def test_an_https_service_gets_a_tls_channel(self):
        conn, insecure, secure = self._connect("https://sysml.example.com:8443")
        insecure.assert_not_called()
        target, credentials = secure.call_args.args
        assert target == "sysml.example.com:8443"
        assert isinstance(credentials, grpc.ChannelCredentials)
        assert secure.call_args.kwargs == {"options": CHANNEL_OPTIONS}
        assert conn.url == "https://sysml.example.com:8443"

    def test_root_certificates_are_trusted_in_place_of_the_systems(self, tmp_path):
        pem = tmp_path / "ca.pem"
        pem.write_bytes(b"-----BEGIN CERTIFICATE-----\n")
        with patch('grpc.ssl_channel_credentials') as credentials:
            self._connect("https://sysml.example.com", root_certificates=pem)
        credentials.assert_called_once_with(root_certificates=b"-----BEGIN CERTIFICATE-----\n")

    def test_an_http_url_is_cleartext(self):
        conn, insecure, secure = self._connect("http://sysml.example.com:9000")
        secure.assert_not_called()
        insecure.assert_called_once_with("sysml.example.com:9000", options=CHANNEL_OPTIONS)
        assert (conn.host, conn.port, conn.url) == ("sysml.example.com", 9000, "http://sysml.example.com:9000")

    def test_root_certificates_need_an_https_service(self):
        with pytest.raises(ValueError, match="https"):
            self._connect("sysml.example.com:9000", root_certificates=b"pem")

    def test_root_certificates_must_be_pem_or_a_path(self):
        with pytest.raises(ValueError, match="PEM"):
            self._connect("https://sysml.example.com", root_certificates=42)

    @pytest.mark.parametrize("protocol", ["grpc", "connect"])
    @pytest.mark.parametrize("pem", [b"", bytearray(), b" \n"])
    def test_empty_root_certificates_do_not_fall_back_to_the_systems(self, tmp_path, protocol, pem):
        path = tmp_path / "ca.pem"
        path.write_bytes(pem)
        for given in (pem, path):
            with pytest.raises(ValueError, match="no PEM certificate"):
                self._connect("https://sysml.example.com", protocol=protocol, root_certificates=given)

    def test_empty_root_certificates_are_refused_below_a_connection_too(self):
        with pytest.raises(ValueError, match="no PEM certificate"):
            open_channel("localhost:1", tls=True, root_certificates=b"")
        with pytest.raises(ValueError, match="no PEM certificate"):
            ConnectClient(ServiceAddress("https", "localhost", 1), root_certificates=b"")

    def test_json_needs_the_connect_protocol(self):
        with pytest.raises(ValueError, match="protocol='connect'"):
            self._connect("localhost:9000", encoding="json")

    @pytest.mark.parametrize("option", [{"protocol": "grpc-web"}, {"encoding": "xml", "protocol": "connect"}])
    def test_an_unknown_protocol_or_encoding_is_refused(self, option):
        with pytest.raises(ValueError, match="must be one of"):
            self._connect("localhost:9000", **option)

    def test_the_connect_protocol_opens_no_grpc_channel(self):
        conn, insecure, secure = self._connect("https://sysml.example.com", protocol="connect", encoding="json")
        insecure.assert_not_called()
        secure.assert_not_called()
        assert isinstance(conn._channel, ConnectClient)
        assert conn._channel.encoding == "json"
        conn.close()

    def test_connect_passes_the_transport_options_on(self):
        with patch("opensysml.Connection") as connection:
            opensysml.connect("https://sysml.example.com", protocol="connect", encoding="json", root_certificates=b"x")
        kwargs = connection.call_args.kwargs
        assert (kwargs["protocol"], kwargs["encoding"], kwargs["root_certificates"]) == ("connect", "json", b"x")

    def test_a_token_in_clear_to_another_machine_is_warned_of(self):
        with pytest.warns(InsecureTokenWarning, match="https"):
            self._connect("sysml.example.com:9000", token="t")

    @pytest.mark.parametrize("address", ["localhost:9000", "127.0.0.1:9000", "https://sysml.example.com"])
    def test_a_token_kept_private_is_not_warned_of(self, address):
        with warnings.catch_warnings():
            warnings.simplefilter("error")
            self._connect(address, token="t")

    def test_engines_external_is_a_capability_name(self):
        assert CAPABILITY_ENGINES_EXTERNAL == "engines_external"


class _Fake(http.server.BaseHTTPRequestHandler):
    """Answers each POST with what the test queued, recording what was sent."""

    protocol_version = "HTTP/1.1"

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self.server.requests.append((self.path, dict(self.headers.items()), body))
        status, headers, answer, delay, close, length, drip = self.server.answers.pop(0)
        if delay:
            time.sleep(delay)
        if status is None:
            self.close_connection = True
            return
        self.send_response(status)
        for name, value in headers.items():
            self.send_header(name, value)
        if length == "chunked":
            self.send_header("Transfer-Encoding", "chunked")
            answer = b"%x\r\n%s\r\n0\r\n\r\n" % (len(answer), answer)
        else:
            self.send_header("Content-Length", str(len(answer) if length is None else length))
        if close:
            self.send_header("Connection", "close")
            self.close_connection = True
        self.end_headers()
        if not drip:
            self.wfile.write(answer)
            return
        for byte in answer:
            self.wfile.write(bytes([byte]))
            self.wfile.flush()
            time.sleep(drip)

    def log_message(self, *args):
        pass


@pytest.fixture
def fake():
    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), _Fake)
    server.daemon_threads = True
    server.requests, server.answers = [], []

    def answer(status=200, body=b"", content_type="application/proto", delay=0.0, close=False,
               length=None, drip=0.0, **headers):
        """Queue an answer; status None drops the connection unanswered, length
        sends that Content-Length instead ("chunked" sends the body chunked), and drip sends the body a byte at a time."""
        headers = {"Content-Type": content_type, **{k.replace("_", "-"): v for k, v in headers.items()}}
        server.answers.append((status, headers, body, delay, close, length, drip))

    server.answer = answer
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    server.address = ServiceAddress("http", "127.0.0.1", server.server_address[1])
    try:
        yield server
    finally:
        server.shutdown()
        server.server_close()


def _info(version="v9"):
    return sysml_pb2.ServerInfoResponse(version=version, capabilities=["engines"])


class TestConnectProtocol:
    def test_a_call_is_one_post_with_the_protocol_headers(self, fake):
        fake.answer(body=_info().SerializeToString())
        with ConnectClient(fake.address, token="tok") as client:
            response = client.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=7)
        assert response.version == "v9"
        path, headers, body = fake.requests[0]
        assert path == "/sysml.SysMLService/GetServerInfo"
        assert headers["Content-Type"] == "application/proto"
        assert headers["Connect-Protocol-Version"] == "1"
        assert headers["Authorization"] == "Bearer tok"
        assert 6000 < int(headers["Connect-Timeout-Ms"]) <= 7000
        assert body == b""

    def test_no_deadline_sends_no_timeout(self, fake):
        fake.answer(body=_info().SerializeToString())
        with ConnectClient(fake.address) as client:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=None)
        assert "Connect-Timeout-Ms" not in fake.requests[0][1]
        assert "Authorization" not in fake.requests[0][1]

    def test_json_bodies_go_both_ways(self, fake):
        fake.answer(
            body=json.dumps({"version": "v9", "capabilities": ["engines"], "futureField": 1}).encode(),
            content_type="application/json",
        )
        with ConnectClient(fake.address, encoding="json") as client:
            response = client.GetSymbol(sysml_pb2.GetSymbolRequest(model_hash="h", symbol_id="P::A"))
        _, headers, body = fake.requests[0]
        assert headers["Content-Type"] == "application/json"
        assert json.loads(body) == {"modelHash": "h", "symbolId": "P::A"}
        assert response.DESCRIPTOR.name == "SymbolResponse"

    def test_json_answer_parsed_into_the_methods_response(self, fake):
        fake.answer(body=b'{"version":"v9","capabilities":["engines"]}', content_type="application/json; charset=utf-8")
        with ConnectClient(fake.address, encoding="json") as client:
            assert client.GetServerInfo(sysml_pb2.ServerInfoRequest()).capabilities == ["engines"]

    def test_a_gzip_answer_is_inflated(self, fake):
        fake.answer(body=gzip.compress(_info().SerializeToString()), Content_Encoding="gzip")
        with ConnectClient(fake.address) as client:
            assert client.GetServerInfo(sysml_pb2.ServerInfoRequest()).version == "v9"
        assert fake.requests[0][1]["Accept-Encoding"] == "gzip"

    def test_an_answer_in_an_unasked_coding_is_refused(self, fake):
        fake.answer(body=b"x", Content_Encoding="br")
        with ConnectClient(fake.address) as client, pytest.raises(ConnectCallError) as caught:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.INTERNAL

    def test_idle_connections_are_reused(self, fake):
        for _ in range(3):
            fake.answer(body=_info().SerializeToString())
        with ConnectClient(fake.address) as client:
            for _ in range(3):
                client.GetServerInfo(sysml_pb2.ServerInfoRequest())
            assert len(client._idle) == 1

    def test_a_connection_the_service_closed_is_replaced_once(self, fake):
        fake.answer(body=_info().SerializeToString(), close=True)
        fake.answer(body=_info("v10").SerializeToString())
        with ConnectClient(fake.address) as client:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest())
            assert client._idle == []
            assert client.GetServerInfo(sysml_pb2.ServerInfoRequest()).version == "v10"

    def test_an_idle_connection_dropped_meanwhile_is_replaced_before_the_call(self, fake):
        fake.answer(body=_info().SerializeToString())
        fake.answer(body=_info("v10").SerializeToString())
        with ConnectClient(fake.address) as client:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest())
            stale = client._idle[0]
            stale.sock.shutdown(socket.SHUT_RDWR)
            assert client.GetServerInfo(sysml_pb2.ServerInfoRequest()).version == "v10"
        assert len(fake.requests) == 2

    def test_a_call_whose_connection_drops_unanswered_is_not_sent_again(self, fake):
        fake.answer(body=_info().SerializeToString())
        fake.answer(status=None)
        fake.answer(body=_info("v10").SerializeToString())
        with ConnectClient(fake.address) as client:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest())
            with pytest.raises(ConnectCallError) as caught:
                client.Instantiate(sysml_pb2.InstantiateRequest(model_hash="h"))
        assert caught.value.code() == grpc.StatusCode.UNAVAILABLE
        assert "unknown" in caught.value.details()
        assert len(fake.requests) == 2

    def test_an_answer_shorter_than_its_length_is_refused(self, fake):
        body = _info().SerializeToString()
        fake.answer(body=body, length=len(body) + 8, close=True)
        with ConnectClient(fake.address) as client:
            with pytest.raises(ConnectCallError) as caught:
                client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.INTERNAL

    def test_an_answer_that_closes_the_connection_still_meets_the_deadline(self, fake):
        fake.answer(body=b"x" * 40, close=True, drip=0.05)
        with ConnectClient(fake.address) as client:
            started = time.monotonic()
            with pytest.raises(ConnectCallError) as caught:
                client.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.5)
        assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
        assert time.monotonic() - started < 1.5

    def test_an_answer_over_the_bound_is_refused(self, fake, monkeypatch):
        monkeypatch.setattr("opensysml.transport.MAX_RESPONSE_BYTES", 64)
        fake.answer(body=b"x" * 65)
        with ConnectClient(fake.address) as client:
            with pytest.raises(ConnectCallError) as caught:
                client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.RESOURCE_EXHAUSTED

    def test_headers_finishing_after_the_deadline_time_out_a_bodyless_answer(self, fake, monkeypatch):
        import http.client
        fake.answer(body=b"")
        getresponse = http.client.HTTPConnection.getresponse

        def slow(connection):
            response = getresponse(connection)
            time.sleep(0.3)
            return response

        monkeypatch.setattr(http.client.HTTPConnection, "getresponse", slow)
        with ConnectClient(fake.address) as client:
            with pytest.raises(ConnectCallError) as caught:
                client.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.2)
        assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED

    @pytest.mark.parametrize("start,piece", [
        (b"", b"H"),
        (b"HTTP/1.1 200 OK\r\nContent-Length: 0\r\n", b"X-Pad: a\r\n"),
        (b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n", b"0"),
        (b"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n", b"X-Pad: a\r\n"),
    ], ids=["status line", "headers", "chunk size", "trailers"])
    def test_an_answer_arriving_in_pieces_meets_the_deadline(self, start, piece):
        def drip(listener):
            peer, _ = listener.accept()
            with peer:
                peer.recv(1 << 16)
                peer.sendall(start)
                try:
                    for _ in range(60):
                        peer.sendall(piece)
                        time.sleep(0.05)
                except OSError:
                    pass  # The client hung up at its deadline.

        with socket.create_server(("127.0.0.1", 0)) as listener:
            threading.Thread(target=drip, args=(listener,), daemon=True).start()
            address = ServiceAddress("http", "127.0.0.1", listener.getsockname()[1])
            with ConnectClient(address) as client:
                started = time.monotonic()
                with pytest.raises(ConnectCallError) as caught:
                    client.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.3)
                took = time.monotonic() - started
        assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
        assert took < 1.5

    def test_a_whole_answer_is_not_timed_after_its_last_byte(self, fake, monkeypatch):
        import http.client
        import opensysml.transport as transport
        fake.answer(body=sysml_pb2.ServerInfoResponse(version="v").SerializeToString())
        whole = threading.Event()
        read1 = http.client.HTTPResponse.read1

        def reading(response, n=-1):
            chunk = read1(response, n)
            if response.length == 0:
                whole.set()
            return chunk

        remaining = transport._Deadline.remaining

        def expiring(deadline):
            if whole.is_set():
                raise socket.timeout("deadline passed")
            return remaining(deadline)

        monkeypatch.setattr(http.client.HTTPResponse, "read1", reading)
        monkeypatch.setattr(transport._Deadline, "remaining", expiring)
        with ConnectClient(fake.address) as client:
            answer = client.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=30)
        assert answer.version == "v"

    @pytest.mark.parametrize("close", [False, True])
    def test_a_chunked_body_beside_a_204_is_bounded_too(self, fake, monkeypatch, close):
        monkeypatch.setattr("opensysml.transport.MAX_RESPONSE_BYTES", 64)
        fake.answer(status=204, body=b"x" * 65, length="chunked", close=close)
        with ConnectClient(fake.address) as client:
            with pytest.raises(ConnectCallError) as caught:
                client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.RESOURCE_EXHAUSTED

    def test_a_gzip_answer_inflating_past_the_bound_is_refused(self, fake, monkeypatch):
        monkeypatch.setattr("opensysml.transport.MAX_RESPONSE_BYTES", 64)
        fake.answer(body=gzip.compress(b"\0" * 10_000), Content_Encoding="gzip")
        with ConnectClient(fake.address) as client:
            with pytest.raises(ConnectCallError) as caught:
                client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.RESOURCE_EXHAUSTED

    def test_a_truncated_gzip_answer_is_refused(self, fake):
        fake.answer(body=gzip.compress(_info().SerializeToString())[:-6], Content_Encoding="gzip")
        with ConnectClient(fake.address) as client:
            with pytest.raises(ConnectCallError) as caught:
                client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.INTERNAL

    def test_root_certificates_replace_the_systems(self, tmp_path):
        cert, _ = _certificate(tmp_path)
        address = ServiceAddress("https", "localhost", 1)
        given = ConnectClient(address, root_certificates=open(cert, "rb").read())
        system = ConnectClient(address)
        assert given._tls.cert_store_stats()["x509"] == 1
        assert system._tls.cert_store_stats()["x509"] != 1

    def test_a_closed_client_sends_nothing(self, fake):
        client = ConnectClient(fake.address)
        client.close()
        with pytest.raises(ConnectCallError) as caught:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.CANCELLED
        assert fake.requests == []

    def test_an_unknown_method_is_no_attribute(self, fake):
        with ConnectClient(fake.address) as client, pytest.raises(AttributeError):
            client.NoSuchMethod


def _refused(fake, error, status=404, **options):
    fake.answer(status=status, body=json.dumps(error).encode(), content_type="application/json", **options)
    with ConnectClient(fake.address) as client, pytest.raises(ConnectCallError) as caught:
        client.GetSymbol(sysml_pb2.GetSymbolRequest())
    return caught.value


class TestConnectErrors:
    def test_a_connect_error_carries_its_code_and_message(self, fake):
        error = _refused(fake, {"code": "not_found", "message": "model not found: abc"})
        assert (error.code(), error.details()) == (grpc.StatusCode.NOT_FOUND, "model not found: abc")
        with pytest.raises(ModelNotFoundError), translate_rpc_errors():
            raise error

    @pytest.mark.parametrize("code,raised", [
        ("unauthenticated", AuthenticationError),
        ("unimplemented", UnsupportedOperationError),
        ("unavailable", ConnectionError),
        ("deadline_exceeded", ServiceTimeoutError),
        ("data_loss", ServiceError),
    ])
    def test_each_code_becomes_the_clients_error(self, fake, code, raised):
        error = _refused(fake, {"code": code, "message": "m"}, status=400)
        with pytest.raises(raised), translate_rpc_errors():
            raise error

    def test_error_details_are_carried_as_grpc_status_details(self, fake):
        view = sysml_pb2.QueryResultView(text="package QResult {}\n").SerializeToString()
        value = base64.b64encode(view).decode().rstrip("=")
        error = _refused(fake, {
            "code": "invalid_argument", "message": "path error",
            "details": [{"type": "sysml.QueryResultView", "value": value}],
        }, status=400, Content_Encoding="identity")
        assert result_view_of(error) == "package QResult {}\n"

    def test_a_gzip_connect_error_is_read(self, fake):
        body = gzip.compress(json.dumps({"code": "not_found", "message": "gone"}).encode())
        fake.answer(status=404, body=body, content_type="application/json", Content_Encoding="gzip")
        with ConnectClient(fake.address) as client, pytest.raises(ConnectCallError) as caught:
            client.GetSymbol(sysml_pb2.GetSymbolRequest())
        assert caught.value.code() == grpc.StatusCode.NOT_FOUND

    @pytest.mark.parametrize("status,code", [
        (502, grpc.StatusCode.UNAVAILABLE), (503, grpc.StatusCode.UNAVAILABLE),
        (401, grpc.StatusCode.UNAUTHENTICATED), (403, grpc.StatusCode.PERMISSION_DENIED),
        (404, grpc.StatusCode.UNIMPLEMENTED), (400, grpc.StatusCode.INTERNAL),
        (418, grpc.StatusCode.UNKNOWN),
    ])
    def test_an_answer_that_is_no_connect_error_infers_the_status(self, fake, status, code):
        fake.answer(status=status, body=b"<html>Bad Gateway</html>", content_type="text/html")
        with ConnectClient(fake.address) as client, pytest.raises(ConnectCallError) as caught:
            client.GetSymbol(sysml_pb2.GetSymbolRequest())
        assert caught.value.code() == code
        assert "Bad Gateway" in caught.value.details()
        assert f"HTTP {status}" in caught.value.details()

    @pytest.mark.parametrize("body", [
        b'{"code":"no_such_code"}', b'{"code":"not_found","message":3}', b"[]",
        b'{"code":"not_found","details":[{"type":"x","value":"!!"}]}', b"\xff",
        b'{"code":["not_found"]}', b'{"code":{"not_found":1}}', b'{"code":7}', b"[" * 100_000,
        b'{"code":"not_found","details":[{"type":"\\ud800","value":""}]}',
        b'{"code":"not_found","message":"\\ud800","details":[{"type":"x","value":""}]}',
    ])
    def test_a_json_body_that_is_no_connect_error_infers_the_status(self, fake, body):
        fake.answer(status=503, body=body, content_type="application/json")
        with ConnectClient(fake.address) as client, pytest.raises(ConnectCallError) as caught:
            client.GetSymbol(sysml_pb2.GetSymbolRequest())
        assert caught.value.code() == grpc.StatusCode.UNAVAILABLE

    @pytest.mark.parametrize("content_type,code", [
        ("application/grpc", grpc.StatusCode.INTERNAL),
        ("application/proto; charset=x", grpc.StatusCode.INTERNAL),
        ("text/html", grpc.StatusCode.UNKNOWN),
    ])
    def test_a_success_of_another_type_is_refused(self, fake, content_type, code):
        fake.answer(body=b"<html/>", content_type=content_type)
        with ConnectClient(fake.address) as client, pytest.raises(ConnectCallError) as caught:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == code

    def test_an_undecodable_answer_is_internal(self, fake):
        fake.answer(body=b"\xff\xff\xff")
        with ConnectClient(fake.address) as client, pytest.raises(ConnectCallError) as caught:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest())
        assert caught.value.code() == grpc.StatusCode.INTERNAL
        assert "protobuf" in caught.value.details()

    def test_a_call_ends_at_its_deadline(self, fake):
        fake.answer(body=_info().SerializeToString(), delay=2.0)
        started = time.monotonic()
        with ConnectClient(fake.address) as client, pytest.raises(ConnectCallError) as caught:
            client.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=0.3)
        assert time.monotonic() - started < 1.5
        assert caught.value.code() == grpc.StatusCode.DEADLINE_EXCEEDED
        with pytest.raises(ServiceTimeoutError), translate_rpc_errors():
            raise caught.value

    def test_an_unreachable_service_is_unavailable(self):
        with socket.socket() as probe:
            probe.bind(("127.0.0.1", 0))
            port = probe.getsockname()[1]
        with ConnectClient(ServiceAddress("http", "127.0.0.1", port)) as client:
            with pytest.raises(ConnectCallError) as caught:
                client.GetServerInfo(sysml_pb2.ServerInfoRequest(), timeout=5)
        assert caught.value.code() == grpc.StatusCode.UNAVAILABLE
        with pytest.raises(ConnectionError), translate_rpc_errors():
            raise caught.value

    def test_a_connection_reads_through_the_connect_protocol(self, fake):
        fake.answer(body=_info().SerializeToString())
        with Connection(fake.address.url, auto_start=False, protocol="connect") as conn:
            assert conn.server_info().version == "v9"
        assert fake.requests[0][0] == "/sysml.SysMLService/GetServerInfo"


# --- against a real service -------------------------------------------------

TOKEN = "transport-token_1"
MODEL = "package P { part def A { attribute x = 2 + 3; } }"


def _certificate(directory):
    """A self-signed certificate for localhost and 127.0.0.1, and its key."""
    from cryptography import x509
    from cryptography.hazmat.primitives import hashes, serialization
    from cryptography.hazmat.primitives.asymmetric import ec
    from cryptography.x509.oid import NameOID
    import ipaddress

    key = ec.generate_private_key(ec.SECP256R1())
    name = x509.Name([x509.NameAttribute(NameOID.COMMON_NAME, "localhost")])
    now = datetime.datetime.now(datetime.timezone.utc)
    certificate = (
        x509.CertificateBuilder()
        .subject_name(name).issuer_name(name).public_key(key.public_key())
        .serial_number(x509.random_serial_number())
        .not_valid_before(now - datetime.timedelta(minutes=5))
        .not_valid_after(now + datetime.timedelta(days=1))
        .add_extension(x509.SubjectAlternativeName([
            x509.DNSName("localhost"), x509.IPAddress(ipaddress.ip_address("127.0.0.1")),
        ]), critical=False)
        .add_extension(x509.BasicConstraints(ca=True, path_length=None), critical=True)
        .sign(key, hashes.SHA256())
    )
    cert_path, key_path = directory / "server.crt", directory / "server.key"
    cert_path.write_bytes(certificate.public_bytes(serialization.Encoding.PEM))
    key_path.write_bytes(key.private_bytes(
        serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption(),
    ))
    return cert_path, key_path


def _serve(*flags):
    process = subprocess.Popen(
        [service_binary(), "-port", "0", "-health-port", "0", "-report-address", *flags],
        stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
    )
    address = process.stdout.readline().decode().strip()
    assert address, "the service reported no address"
    return process, address


@pytest.fixture
def tls_service(tmp_path):
    """A service serving TLS with a certificate only the test trusts, and that certificate."""
    cert, key = _certificate(tmp_path)
    process, address = _serve("-tls-cert", str(cert), "-tls-key", str(key), "-token", TOKEN)
    try:
        yield f"https://localhost:{address.rsplit(':', 1)[1]}", cert
    finally:
        process.kill()
        process.wait(timeout=10)


@pytest.fixture
def cleartext_service():
    process, address = _serve("-token", TOKEN)
    try:
        yield address
    finally:
        process.kill()
        process.wait(timeout=10)


WIRES = [("grpc", "protobuf"), ("connect", "protobuf"), ("connect", "json")]


def _exercise(conn):
    model = conn.load_from_content(MODEL)
    assert conn.get_symbol(model.hash, "P::A").name == "A"
    with pytest.raises(ModelNotFoundError):
        conn.get_symbol("no-such-model", "P::A")
    assert conn.server_info().version


@pytest.mark.integration
class TestAgainstAService:
    @pytest.mark.parametrize("protocol,encoding", WIRES)
    def test_every_wire_over_tls(self, tls_service, protocol, encoding):
        url, cert = tls_service
        with opensysml.connect(url, token=TOKEN, protocol=protocol, encoding=encoding,
                               root_certificates=cert) as conn:
            _exercise(conn)

    @pytest.mark.parametrize("protocol", ["grpc", "connect"])
    def test_an_untrusted_certificate_is_refused(self, tls_service, protocol):
        url, _ = tls_service
        with opensysml.connect(url, token=TOKEN, protocol=protocol, timeout=10) as conn:
            with pytest.raises(ConnectionError):
                conn.server_info()

    @pytest.mark.parametrize("protocol,encoding", WIRES)
    def test_every_wire_in_cleartext(self, cleartext_service, protocol, encoding):
        with opensysml.connect(f"http://{cleartext_service}", token=TOKEN, protocol=protocol,
                               encoding=encoding) as conn:
            _exercise(conn)

    @pytest.mark.parametrize("protocol,encoding", WIRES[1:])
    def test_a_wrong_token_is_refused_over_connect(self, cleartext_service, protocol, encoding):
        with opensysml.connect(cleartext_service, token=TOKEN + "x", protocol=protocol,
                               encoding=encoding) as conn:
            with pytest.raises(AuthenticationError):
                conn.server_info()

    def test_a_private_service_speaks_connect(self, monkeypatch):
        monkeypatch.delenv("OPENSYSML_SERVICE", raising=False)
        with opensysml.connect(protocol="connect", encoding="json") as conn:
            assert conn.url.startswith("http://127.0.0.1:")
            _exercise(conn)
