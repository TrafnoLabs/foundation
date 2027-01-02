package personal

import (
	"strings"

	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// Reasons records that name a person stay.
const (
	// Work is what they did for the tenant, with the number that stood for
	// them.
	Work = "what was done in the tenant is the tenant's, by Deleted person"
	// Proof is kept for as long as the law asks.
	Proof = "proof of what was agreed, asked or paid"
)

// Mail goes with the person whose address a field holds.
func Mail(field string) func(Record) bool {
	return func(r Record) bool {
		return r.Person.Email != "" && strings.EqualFold(r.Text(field), r.Person.Email)
	}
}

// Any goes when one of several would.
func Any(rules ...func(Record) bool) func(Record) bool {
	return func(r Record) bool {
		for _, rule := range rules {
			if rule(r) {
				return true
			}
		}
		return false
	}
}

// Add contributes a source's kinds.
func Add(reg *extensions.Registry, source string, kinds ...Kind) {
	for i, k := range kinds {
		k.Descriptor.Source, k.Descriptor.Order = source, i
		Kinds.Register(reg, k)
	}
}

// Goes is a type whose records go when rule says so.
func Goes(entity string, rule func(Record) bool) Kind {
	return Kind{Descriptor: extensions.Descriptor{ID: entity}, Goes: rule}
}

// Under is a type whose records go with the one of parent that field names.
func Under(parent, field string, entities ...string) (out []Kind) {
	for _, e := range entities {
		out = append(out, Kind{Descriptor: extensions.Descriptor{ID: e}, Under: parent, By: field})
	}
	return out
}

// Stay are types whose records stay, and why.
func Stay(why string, entities ...string) (out []Kind) {
	for _, e := range entities {
		out = append(out, Kind{Descriptor: extensions.Descriptor{ID: e}, Stays: why})
	}
	return out
}

func each(rule func(Record) bool, entities ...string) (out []Kind) {
	for _, e := range entities {
		out = append(out, Goes(e, rule))
	}
	return out
}

// ContributeShipped says it for the library apps Foundation ships.
func ContributeShipped(reg *extensions.Registry) {
	unshared := func(r Record) bool { return r.Is("owner") && !r.True("shared") }

	Add(reg, "approvals", Stay(Proof, "apprConnect", "apprDecision", "apprLink", "apprRequest", "apprShare")...)
	Add(reg, "assignments", append(Stay(Work, "asgAssignment", "asgBoard", "asgBoardVersion", "asgClaim", "asgDiscussion", "asgEntry", "asgStep"), Goes("asgView", Of("person")))...)
	Add(reg, "billing", Stay(Work, "billingHours")...)
	// A household's budget stays with whoever is left in it, but not what
	// their bank gave
	alone := Alone("audience", "audience")
	budget := each(alone, "budgetCategory", "budgetDayOff", "budgetIncome", "budgetLine", "budgetMonth", "budgetPaycheck", "budgetRule", "budgetSheet")
	budget = append(budget, Goes("budgetPlan", Any(Alone("owner", "audience"), alone)), Goes("budgetBank", Any(Of("owner"), alone)))
	for _, k := range Under("budgetBank", "bank", "budgetAccount", "budgetFile", "budgetTransaction") {
		k.Goes = Any(Of("owner"), alone)
		budget = append(budget, k)
	}
	Add(reg, "budget", budget...)
	Add(reg, "calendar", append(append(each(Of("user"), "calAvailability", "calCapacity", "calPlanner", "calTaskPlan"),
		Goes("calBooking", Of("owner")), Goes("calBookingPage", Of("owner")), Goes("calBookingSlot", Of("person")),
		Goes("calCalendar", func(r Record) bool { return r.Is("owner") && !r.Shared() })),
		Under("calCalendar", "calendar", "calEvent", "calOccurrence", "calHold")...)...)
	Add(reg, "clients", Stay(Work, "cwClient", "cwReport")...)
	Add(reg, "controlplane", Stay(Work, "monAlert")...)
	members := Goes("crmGroupMember", unshared)
	members.Under, members.By = "crmGroup", "group"
	Add(reg, "crm", append(Stay(Work, "crmActivity", "crmCall", "crmCompany", "crmContact", "crmDeal", "crmDial", "crmDialPerson", "crmProspect", "crmProspectWatch", "crmRecording"),
		Goes("crmCallLine", Of("person")), Goes("crmGroup", unshared), members, Goes("crmPreference", Of("person")), Goes("crmSavedView", unshared))...)
	Add(reg, "dashboards", Stay(Work, "dashDashboard", "dashReport", "dashWidget")...)
	Add(reg, "docs", append(Stay(Work, "docsComment"), Goes("docsFavourite", Of("user")))...)
	// A follow-up plan is the tenant's work with a customer; a template nobody
	// else may use is its owner's
	Add(reg, "followups", append(Stay(Work, "fuPlan"),
		Goes("fuTemplate", func(r Record) bool { return r.Is("owner") && string(r.Values["shared"]) == "false" }))...)
	Add(reg, "forms", Stay(Work, "formsForm", "formsSubmission")...)
	Add(reg, "gtm", append(Stay(Work, "gtmCampaign", "gtmChannel", "gtmContentItem", "gtmEnrollment", "gtmMailbox", "gtmPlan", "gtmSequenceCall", "gtmSequenceReply", "gtmSequenceSend"),
		Stay(Proof, "gtmConsent", "gtmJoin")...)...)
	// An idea on a shared shelf was given to those who read it
	Add(reg, "ideas", append(each(Of("owner"), "ideaAnswer", "ideaApart", "ideaBecame", "ideaImport", "ideaLink", "ideaPerson", "ideaSorting", "ideaThreads"),
		Goes("idea", Alone("owner", "audience")), Goes("ideaCatalog", Alone("owner", "audience")),
		Goes("ideaPlace", Any(Alone("by", "audience"), Alone("owner", "audience"))),
		Kind{Descriptor: extensions.Descriptor{ID: "ideaReach"}, Under: "idea", By: "of"})...)
	Add(reg, "manuscript", append(append(each(Of("user"), "msDay", "msGoal", "msImport", "msLink", "msReplace", "msShare"),
		Goes("msAuthor", func(r Record) bool { return r.ID == r.me() })),
		Stay(Work, "msBook", "msEdition", "msEditionFile", "msMapChange")...)...)
	Add(reg, "nexus", append(append(append(
		each(Of("user"), "nexusBadgeHolder", "nexusBookOpen", "nexusBotRun", "nexusCardPress", "nexusDocSeen", "nexusIdentity", "nexusLessonDone",
			"nexusLinkClaim", "nexusMember", "nexusSpaceMember", "nexusTopicRead", "nexusWatch"),
		Goes("nexusAgent", func(r Record) bool { return r.True("personal") && r.Is("person") }),
		Goes("nexusDmAsk", Any(Of("by"), Of("user"))), Goes("nexusUserBlock", Any(Of("by"), Of("user"))),
		Goes("nexusGroupAsk", Of("by")), Goes("nexusPostDraft", Of("author")),
		Goes("nexusInvite", Mail("email")), Goes("nexusLinkCode", Mail("email"))),
		Stay(Work, "nexusApproval", "nexusBadge", "nexusBoard", "nexusBook", "nexusChannel", "nexusCommunity", "nexusFeedback", "nexusFeedbackBoard",
			"nexusLessonDraft", "nexusLessonSection", "nexusMessage", "nexusPin", "nexusPostVersion", "nexusReaction", "nexusSpace", "nexusTopicMark", "nexusTriage", "nexusVote")...),
		Stay("the space's own protection", "nexusBlock", "nexusModAction", "nexusReport")...)...)
	Add(reg, "notifications", Goes("notification", Of("recipient")))
	Add(reg, "people", Goes("peopleAway", Of("user")), Goes("peopleProfile", Any(Of("user"), func(r Record) bool { return r.ID == r.me() })))
	// Somebody who deletes their account is out of the directory too; the time
	// off they took stays with the business, which answers for it, as does
	// what was agreed with them, until a staff administrator deletes it
	Add(reg, "staff", append(append(Stay(Work, "staffAdjust", "staffChecklist", "staffClaim", "staffExpense", "staffPrivateWork", "staffStep", "staffTimeOff"), Stay(Proof, "staffConfirm", "staffEdition", "staffFile", "staffPaper", "staffPay", "staffPrivate")...), Goes("staffPerson", Of("user")))...)
	Add(reg, "store", append(Stay(Work, "storeImport", "storeStock"), append(Stay(Proof, "storeRefund"),
		Goes("storePrint", Of("who")), Goes("storeSide", Of("user")))...)...)
	Add(reg, "support", append(Stay(Work, "supEntry", "supTeam", "supTicket", "supTicketTask", "supPolicy", "supDraft", "supHelper", "supHelperRun", "supSurvey", "supRating", "supChat", "supHelp", "supSection", "supArticle", "supHelpNote", "supHelpMiss"), Goes("supReply", Of("owner")))...)
	Add(reg, "tasks", append(Stay(Work, "taskComment", "taskItem", "tasksProject"), Goes("tasksOutsider", Of("user")))...)
	Add(reg, "timetrack", append(Stay(Work, "timeEntry", "timeWeek"), Goes("timeTimer", Of("user")))...)
	Add(reg, "workflows", Stay(Work, "wfExecution", "wfWorkflow")...)
}
