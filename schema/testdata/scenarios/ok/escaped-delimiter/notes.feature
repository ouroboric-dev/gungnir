Feature: Notes

  @api @S01
  Scenario: A note holds three quotes
    When I call "addNote" with:
      """
      Three quotes, escaped: \"\"\" and kept.
      """
    Then the answer is 201
