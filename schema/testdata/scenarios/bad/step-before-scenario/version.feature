Feature: The version
  Given I call "getVersion"
  @api @S01
  Scenario: The API answers
    When I call "getVersion"
