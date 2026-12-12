Feature: The version
  @api @S01
  Scenario: The API answers
    When I call "getVersion"
  Background: the API answers
    Given I call "getVersion"
