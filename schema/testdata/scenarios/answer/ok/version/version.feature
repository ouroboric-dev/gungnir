# Example Studio shows its version.
Feature: The version
  Example Studio answers with the version it runs.

  Background: the API answers
    Given I call "getHealth"
    Then the answer is 200

  @api @S01
  Scenario: The API names its version
    When I call "getVersion"
    Then the answer is 200
    And I keep "version" as "v"

  @browser @S02
  Scenario: The home page shows the version
    When I open the home page
    Then the page says "Version"
