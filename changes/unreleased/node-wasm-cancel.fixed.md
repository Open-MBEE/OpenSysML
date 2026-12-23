- **Stop the Node WASM worker when a dispatched call is cancelled or times out.**
  Open a new connection to continue after termination. Cancelling a waiting call
  does not close the connection, and inline WASM calls remain non-interruptible.
