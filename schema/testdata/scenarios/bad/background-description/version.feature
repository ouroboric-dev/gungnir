Feature: The version
  Background: the API answers
    The API is up.
    Given I call "getVersion"
  @api @S01
  Scenario: The API answers
    When I call "getVersion"
