package uicomponents

// mui.yearCalendar (forge 83a-2)
func init() {
	specs = append(specs, spec{id: "mui.yearCalendar", title: "Year calendar", category: "Input",
		tags: []string{"calendar", "year", "days off", "holidays", "leave", "vacation", "dates", "pick"},
		description: "A whole year as twelve small months, for picking days rather than times (forge 83a-2): days off, holidays, leave. A press sends one day, and a drag across days a run of them, even over a month's end; the arrow keys move and Shift takes a run. " +
			"Marked days differ by shape as well as colour: taken is filled, paid is lightly filled with a line around it, offered has a dashed line. Without a select handler it is only shown. For things at a time of day use mui.calendar.",
		props: `"year":{"type":"number","description":"The year shown; today's when left out"},` +
			`"days":{"type":"array","description":"The marked days: {date, kind, title}; taken when kind is left out","items":{"type":"object","properties":{"date":{"type":"string","description":"YYYY-MM-DD"},"kind":{"type":"string","enum":["taken","paid","offered"]},"title":{"type":"string","description":"What the day is, such as the holiday's name"}},"required":["date"]}},` +
			`"words":{"type":"object","description":"What each kind is called to a screen reader and in the tooltip: {taken, paid, offered}"},` +
			`"today":{"type":"string","description":"Today, YYYY-MM-DD, in the page's own zone; underlined"},` +
			`"label":{"type":"string","description":"Its accessible name, such as Days off in 2027"},` + sx,
		events:  ev("select", "A day was pressed or a run dragged over: payload {from, to, one, date}, from and to both included, one true for a single day, date the day it began on"),
		example: `{"type":"mui.yearCalendar","key":"off","props":{"year":2027,"label":"Days off in 2027","days":[{"date":"2027-07-05","kind":"taken","title":"Independence Day"},{"date":"2027-09-06","kind":"offered","title":"Labor Day"}]},"on":{"select":{"handler":"onDays","payload":{"from":"event.from","to":"event.to"}}}}`,
	})
}
