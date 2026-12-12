Feature: The version
  @api @S01
  Scenario: The API answers
    When I call "getVersion" with:
      # The body follows.
      """
      {}
      """
