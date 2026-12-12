Feature: The version
  Background: the API answers
    Given I call "getVersion"
  Background: the API answers again
    Given I call "getVersion"
  @api @S01
  Scenario: The API answers
    When I call "getVersion"
