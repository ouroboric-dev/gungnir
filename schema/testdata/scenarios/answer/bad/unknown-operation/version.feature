Feature: The version
  @api @S01
  Scenario: The API names its version
    When I call "getVersions"
    Then the answer is 200
