package org.openmbee.opensysml.internal;

import com.google.protobuf.Message;

/** A unary RPC channel owned by a connection. */
public interface RpcTransport extends AutoCloseable {
  <T extends Message> T call(String method, Message request, T responseDefault);

  @Override
  void close();
}
