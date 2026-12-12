Feature: The home page
	Example Studio opens on its home page.
	# The description ends here.

	@browser
	@S01 @smoke
	Scenario: The home page opens
		When I open the home page
		# A comment between steps.

		Then the page says 'Welcome'
		But the page says 'Example Studio'   
