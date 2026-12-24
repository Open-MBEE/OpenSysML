package org.openmbee.opensysml;

/**
 * An {@link Instance} named an object of a held population that is gone: the model left the
 * service's cache and was loaded again since the object was answered, or the object came from
 * another service, so its id may be another object's now. Instantiate or fetch it again.
 */
public class StaleInstanceException extends ServiceException {

  private static final long serialVersionUID = 1L;

  /**
   * Creates the exception.
   *
   * @param message what the service reported
   */
  public StaleInstanceException(String message) {
    super(StatusCode.FAILED_PRECONDITION, message);
  }
}
