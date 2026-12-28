//go:build go1.22

package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/oapi-codegen/runtime"
)

// Defines values for CombinedViewContextDTOType.
const (
	CombinedView CombinedViewContextDTOType = "combinedView"
)

// Valid indicates whether the value is a known member of the CombinedViewContextDTOType enum.
func (e CombinedViewContextDTOType) Valid() bool {
	switch e {
	case CombinedView:
		return true
	default:
		return false
	}
}

// Defines values for CompetencyTaxonomy.
const (
	ANALYZE    CompetencyTaxonomy = "ANALYZE"
	APPLY      CompetencyTaxonomy = "APPLY"
	CREATE     CompetencyTaxonomy = "CREATE"
	EVALUATE   CompetencyTaxonomy = "EVALUATE"
	REMEMBER   CompetencyTaxonomy = "REMEMBER"
	UNDERSTAND CompetencyTaxonomy = "UNDERSTAND"
)

// Valid indicates whether the value is a known member of the CompetencyTaxonomy enum.
func (e CompetencyTaxonomy) Valid() bool {
	switch e {
	case ANALYZE:
		return true
	case APPLY:
		return true
	case CREATE:
		return true
	case EVALUATE:
		return true
	case REMEMBER:
		return true
	case UNDERSTAND:
		return true
	default:
		return false
	}
}

// Defines values for DifficultyLevel.
const (
	EASY   DifficultyLevel = "EASY"
	HARD   DifficultyLevel = "HARD"
	MEDIUM DifficultyLevel = "MEDIUM"
)

// Valid indicates whether the value is a known member of the DifficultyLevel enum.
func (e DifficultyLevel) Valid() bool {
	switch e {
	case EASY:
		return true
	case HARD:
		return true
	case MEDIUM:
		return true
	default:
		return false
	}
}

// Defines values for EpisodeHintDTOLevel.
const (
	Active  EpisodeHintDTOLevel = "active"
	Ambient EpisodeHintDTOLevel = "ambient"
)

// Valid indicates whether the value is a known member of the EpisodeHintDTOLevel enum.
func (e EpisodeHintDTOLevel) Valid() bool {
	switch e {
	case Active:
		return true
	case Ambient:
		return true
	default:
		return false
	}
}

// Defines values for ExerciseMode.
const (
	INDIVIDUAL ExerciseMode = "INDIVIDUAL"
	TEAM       ExerciseMode = "TEAM"
)

// Valid indicates whether the value is a known member of the ExerciseMode enum.
func (e ExerciseMode) Valid() bool {
	switch e {
	case INDIVIDUAL:
		return true
	case TEAM:
		return true
	default:
		return false
	}
}

// Defines values for ExerciseType.
const (
	FILEUPLOAD  ExerciseType = "FILE_UPLOAD"
	MODELING    ExerciseType = "MODELING"
	PROGRAMMING ExerciseType = "PROGRAMMING"
	QUIZ        ExerciseType = "QUIZ"
	TEXT        ExerciseType = "TEXT"
)

// Valid indicates whether the value is a known member of the ExerciseType enum.
func (e ExerciseType) Valid() bool {
	switch e {
	case FILEUPLOAD:
		return true
	case MODELING:
		return true
	case PROGRAMMING:
		return true
	case QUIZ:
		return true
	case TEXT:
		return true
	default:
		return false
	}
}

// Defines values for IncludedInOverallScore.
const (
	INCLUDEDASBONUS    IncludedInOverallScore = "INCLUDED_AS_BONUS"
	INCLUDEDCOMPLETELY IncludedInOverallScore = "INCLUDED_COMPLETELY"
	NOTINCLUDED        IncludedInOverallScore = "NOT_INCLUDED"
)

// Valid indicates whether the value is a known member of the IncludedInOverallScore enum.
func (e IncludedInOverallScore) Valid() bool {
	switch e {
	case INCLUDEDASBONUS:
		return true
	case INCLUDEDCOMPLETELY:
		return true
	case NOTINCLUDED:
		return true
	default:
		return false
	}
}

// Defines values for IngestionStateResponseDTOState.
const (
	DONE       IngestionStateResponseDTOState = "DONE"
	NOTSTARTED IngestionStateResponseDTOState = "NOT_STARTED"
)

// Valid indicates whether the value is a known member of the IngestionStateResponseDTOState enum.
func (e IngestionStateResponseDTOState) Valid() bool {
	switch e {
	case DONE:
		return true
	case NOTSTARTED:
		return true
	default:
		return false
	}
}

// Defines values for IrisChatMode.
const (
	COURSECHAT              IrisChatMode = "COURSE_CHAT"
	LECTURECHAT             IrisChatMode = "LECTURE_CHAT"
	PROGRAMMINGEXERCISECHAT IrisChatMode = "PROGRAMMING_EXERCISE_CHAT"
	TEXTEXERCISECHAT        IrisChatMode = "TEXT_EXERCISE_CHAT"
)

// Valid indicates whether the value is a known member of the IrisChatMode enum.
func (e IrisChatMode) Valid() bool {
	switch e {
	case COURSECHAT:
		return true
	case LECTURECHAT:
		return true
	case PROGRAMMINGEXERCISECHAT:
		return true
	case TEXTEXERCISECHAT:
		return true
	default:
		return false
	}
}

// Defines values for IrisMessageRole.
const (
	ARTIFACT IrisMessageRole = "ARTIFACT"
	COMMAND  IrisMessageRole = "COMMAND"
	CTXSWAP  IrisMessageRole = "CTXSWAP"
	LLM      IrisMessageRole = "LLM"
	SUMMARY  IrisMessageRole = "SUMMARY"
	SYSTEM   IrisMessageRole = "SYSTEM"
	TOOL     IrisMessageRole = "TOOL"
	USER     IrisMessageRole = "USER"
)

// Valid indicates whether the value is a known member of the IrisMessageRole enum.
func (e IrisMessageRole) Valid() bool {
	switch e {
	case ARTIFACT:
		return true
	case COMMAND:
		return true
	case CTXSWAP:
		return true
	case LLM:
		return true
	case SUMMARY:
		return true
	case SYSTEM:
		return true
	case TOOL:
		return true
	case USER:
		return true
	default:
		return false
	}
}

// Defines values for LectureSearchRequestDTOSelection.
const (
	CLOUDAI LectureSearchRequestDTOSelection = "CLOUD_AI"
	LOCALAI LectureSearchRequestDTOSelection = "LOCAL_AI"
)

// Valid indicates whether the value is a known member of the LectureSearchRequestDTOSelection enum.
func (e LectureSearchRequestDTOSelection) Valid() bool {
	switch e {
	case CLOUDAI:
		return true
	case LOCALAI:
		return true
	default:
		return false
	}
}

// Defines values for PipelineEnum.
const (
	IRISCHATCOMPACTION                 PipelineEnum = "IRIS_CHAT_COMPACTION"
	IRISCHATCOURSEMESSAGE              PipelineEnum = "IRIS_CHAT_COURSE_MESSAGE"
	IRISCHATEXERCISEAGENTMESSAGE       PipelineEnum = "IRIS_CHAT_EXERCISE_AGENT_MESSAGE"
	IRISCHATEXERCISEMESSAGE            PipelineEnum = "IRIS_CHAT_EXERCISE_MESSAGE"
	IRISCHATLECTUREMESSAGE             PipelineEnum = "IRIS_CHAT_LECTURE_MESSAGE"
	IRISCITATIONPIPELINE               PipelineEnum = "IRIS_CITATION_PIPELINE"
	IRISCODEFEEDBACK                   PipelineEnum = "IRIS_CODE_FEEDBACK"
	IRISCOMPETENCYGENERATION           PipelineEnum = "IRIS_COMPETENCY_GENERATION"
	IRISFAQINGESTION                   PipelineEnum = "IRIS_FAQ_INGESTION"
	IRISFAQRETRIEVALPIPELINE           PipelineEnum = "IRIS_FAQ_RETRIEVAL_PIPELINE"
	IRISGLOBALSEARCHPIPELINE           PipelineEnum = "IRIS_GLOBAL_SEARCH_PIPELINE"
	IRISINCONSISTENCYCHECK             PipelineEnum = "IRIS_INCONSISTENCY_CHECK"
	IRISINTERACTIONSUGGESTION          PipelineEnum = "IRIS_INTERACTION_SUGGESTION"
	IRISLECTUREINGESTION               PipelineEnum = "IRIS_LECTURE_INGESTION"
	IRISLECTURERETRIEVALPIPELINE       PipelineEnum = "IRIS_LECTURE_RETRIEVAL_PIPELINE"
	IRISLECTURESUMMARYPIPELINE         PipelineEnum = "IRIS_LECTURE_SUMMARY_PIPELINE"
	IRISMCQGENERATIONPIPELINE          PipelineEnum = "IRIS_MCQ_GENERATION_PIPELINE"
	IRISRERANKERPIPELINE               PipelineEnum = "IRIS_RERANKER_PIPELINE"
	IRISREWRITINGPIPELINE              PipelineEnum = "IRIS_REWRITING_PIPELINE"
	IRISSESSIONTITLEGENERATIONPIPELINE PipelineEnum = "IRIS_SESSION_TITLE_GENERATION_PIPELINE"
	IRISSUMMARYPIPELINE                PipelineEnum = "IRIS_SUMMARY_PIPELINE"
	IRISTUTORSUGGESTIONPIPELINE        PipelineEnum = "IRIS_TUTOR_SUGGESTION_PIPELINE"
	IRISVIDEOTRANSCRIPTIONINGESTION    PipelineEnum = "IRIS_VIDEO_TRANSCRIPTION_INGESTION"
	NOTSET                             PipelineEnum = "NOT_SET"
)

// Valid indicates whether the value is a known member of the PipelineEnum enum.
func (e PipelineEnum) Valid() bool {
	switch e {
	case IRISCHATCOMPACTION:
		return true
	case IRISCHATCOURSEMESSAGE:
		return true
	case IRISCHATEXERCISEAGENTMESSAGE:
		return true
	case IRISCHATEXERCISEMESSAGE:
		return true
	case IRISCHATLECTUREMESSAGE:
		return true
	case IRISCITATIONPIPELINE:
		return true
	case IRISCODEFEEDBACK:
		return true
	case IRISCOMPETENCYGENERATION:
		return true
	case IRISFAQINGESTION:
		return true
	case IRISFAQRETRIEVALPIPELINE:
		return true
	case IRISGLOBALSEARCHPIPELINE:
		return true
	case IRISINCONSISTENCYCHECK:
		return true
	case IRISINTERACTIONSUGGESTION:
		return true
	case IRISLECTUREINGESTION:
		return true
	case IRISLECTURERETRIEVALPIPELINE:
		return true
	case IRISLECTURESUMMARYPIPELINE:
		return true
	case IRISMCQGENERATIONPIPELINE:
		return true
	case IRISRERANKERPIPELINE:
		return true
	case IRISREWRITINGPIPELINE:
		return true
	case IRISSESSIONTITLEGENERATIONPIPELINE:
		return true
	case IRISSUMMARYPIPELINE:
		return true
	case IRISTUTORSUGGESTIONPIPELINE:
		return true
	case IRISVIDEOTRANSCRIPTIONINGESTION:
		return true
	case NOTSET:
		return true
	default:
		return false
	}
}

// Defines values for PipelineExecutionSettingsDTOSupportLevel.
const (
	High     PipelineExecutionSettingsDTOSupportLevel = "high"
	Low      PipelineExecutionSettingsDTOSupportLevel = "low"
	Moderate PipelineExecutionSettingsDTOSupportLevel = "moderate"
)

// Valid indicates whether the value is a known member of the PipelineExecutionSettingsDTOSupportLevel enum.
func (e PipelineExecutionSettingsDTOSupportLevel) Valid() bool {
	switch e {
	case High:
		return true
	case Low:
		return true
	case Moderate:
		return true
	default:
		return false
	}
}

// Defines values for ServiceStatus.
const (
	DEGRADED ServiceStatus = "DEGRADED"
	DOWN     ServiceStatus = "DOWN"
	UP       ServiceStatus = "UP"
	WARN     ServiceStatus = "WARN"
)

// Valid indicates whether the value is a known member of the ServiceStatus enum.
func (e ServiceStatus) Valid() bool {
	switch e {
	case DEGRADED:
		return true
	case DOWN:
		return true
	case UP:
		return true
	case WARN:
		return true
	default:
		return false
	}
}

// Defines values for SlidesContextDTOType.
const (
	Slides SlidesContextDTOType = "slides"
)

// Valid indicates whether the value is a known member of the SlidesContextDTOType enum.
func (e SlidesContextDTOType) Valid() bool {
	switch e {
	case Slides:
		return true
	default:
		return false
	}
}

// Defines values for StruggleAlertBoundaryTypes.
const (
	StruggleAlertBoundaryTypesE4    StruggleAlertBoundaryTypes = "E4"
	StruggleAlertBoundaryTypesFM    StruggleAlertBoundaryTypes = "FM"
	StruggleAlertBoundaryTypesN1    StruggleAlertBoundaryTypes = "N1"
	StruggleAlertBoundaryTypesSTATE StruggleAlertBoundaryTypes = "STATE"
	StruggleAlertBoundaryTypesTPS   StruggleAlertBoundaryTypes = "TPS"
)

// Valid indicates whether the value is a known member of the StruggleAlertBoundaryTypes enum.
func (e StruggleAlertBoundaryTypes) Valid() bool {
	switch e {
	case StruggleAlertBoundaryTypesE4:
		return true
	case StruggleAlertBoundaryTypesFM:
		return true
	case StruggleAlertBoundaryTypesN1:
		return true
	case StruggleAlertBoundaryTypesSTATE:
		return true
	case StruggleAlertBoundaryTypesTPS:
		return true
	default:
		return false
	}
}

// Defines values for StruggleAlertPath.
const (
	Armed    StruggleAlertPath = "armed"
	Discrete StruggleAlertPath = "discrete"
	E6       StruggleAlertPath = "e6"
)

// Valid indicates whether the value is a known member of the StruggleAlertPath enum.
func (e StruggleAlertPath) Valid() bool {
	switch e {
	case Armed:
		return true
	case Discrete:
		return true
	case E6:
		return true
	default:
		return false
	}
}

// Defines values for StruggleAlertPrimaryBoundary.
const (
	StruggleAlertPrimaryBoundaryE4    StruggleAlertPrimaryBoundary = "E4"
	StruggleAlertPrimaryBoundaryFM    StruggleAlertPrimaryBoundary = "FM"
	StruggleAlertPrimaryBoundaryN1    StruggleAlertPrimaryBoundary = "N1"
	StruggleAlertPrimaryBoundarySTATE StruggleAlertPrimaryBoundary = "STATE"
	StruggleAlertPrimaryBoundaryTPS   StruggleAlertPrimaryBoundary = "TPS"
)

// Valid indicates whether the value is a known member of the StruggleAlertPrimaryBoundary enum.
func (e StruggleAlertPrimaryBoundary) Valid() bool {
	switch e {
	case StruggleAlertPrimaryBoundaryE4:
		return true
	case StruggleAlertPrimaryBoundaryFM:
		return true
	case StruggleAlertPrimaryBoundaryN1:
		return true
	case StruggleAlertPrimaryBoundarySTATE:
		return true
	case StruggleAlertPrimaryBoundaryTPS:
		return true
	default:
		return false
	}
}

// Defines values for StruggleInterventionPipelineExecutionDTOIntent.
const (
	ConfirmClose StruggleInterventionPipelineExecutionDTOIntent = "confirm_close"
	Decide       StruggleInterventionPipelineExecutionDTOIntent = "decide"
	HelpRequest  StruggleInterventionPipelineExecutionDTOIntent = "help_request"
)

// Valid indicates whether the value is a known member of the StruggleInterventionPipelineExecutionDTOIntent enum.
func (e StruggleInterventionPipelineExecutionDTOIntent) Valid() bool {
	switch e {
	case ConfirmClose:
		return true
	case Decide:
		return true
	case HelpRequest:
		return true
	default:
		return false
	}
}

// Defines values for StruggleInterventionPipelineExecutionDTOProactivityMode.
const (
	Pull StruggleInterventionPipelineExecutionDTOProactivityMode = "pull"
	Push StruggleInterventionPipelineExecutionDTOProactivityMode = "push"
)

// Valid indicates whether the value is a known member of the StruggleInterventionPipelineExecutionDTOProactivityMode enum.
func (e StruggleInterventionPipelineExecutionDTOProactivityMode) Valid() bool {
	switch e {
	case Pull:
		return true
	case Push:
		return true
	default:
		return false
	}
}

// Defines values for ValidationErrorStatusCode.
const (
	N10422 ValidationErrorStatusCode = 10422
)

// Valid indicates whether the value is a known member of the ValidationErrorStatusCode enum.
func (e ValidationErrorStatusCode) Valid() bool {
	switch e {
	case N10422:
		return true
	default:
		return false
	}
}

// Defines values for VideoContextDTOType.
const (
	Video VideoContextDTOType = "video"
)

// Valid indicates whether the value is a known member of the VideoContextDTOType enum.
func (e VideoContextDTOType) Valid() bool {
	switch e {
	case Video:
		return true
	default:
		return false
	}
}

// Defines values for VideoSourceType.
const (
	TUMLIVE VideoSourceType = "TUM_LIVE"
	YOUTUBE VideoSourceType = "YOUTUBE"
)

// Valid indicates whether the value is a known member of the VideoSourceType enum.
func (e VideoSourceType) Valid() bool {
	switch e {
	case TUMLIVE:
		return true
	case YOUTUBE:
		return true
	default:
		return false
	}
}

// AccessContext Course IDs grouped by the user's role, resolved by Artemis before the request is sent.
//
// Pyris treats this as an opaque filter.
type AccessContext struct {
	CourseIds        *[]int     `json:"courseIds,omitempty"`
	EditorCourseIds  *[]int     `json:"editorCourseIds,omitempty"`
	Now              *time.Time `json:"now"`
	StaffCourseIds   *[]int     `json:"staffCourseIds,omitempty"`
	StudentCourseIds *[]int     `json:"studentCourseIds,omitempty"`
	TaCourseIds      *[]int     `json:"taCourseIds,omitempty"`
	Unrestricted     *bool      `json:"unrestricted,omitempty"`
}

// AnswerPostDTO defines model for AnswerPostDTO.
type AnswerPostDTO struct {
	Content      *string `json:"content"`
	Id           int     `json:"id"`
	Redacted     *bool   `json:"redacted,omitempty"`
	ResolvesPost *bool   `json:"resolvesPost"`
	UserID       int     `json:"userID"`
}

// AutonomousTutorPipelineExecutionDTO defines model for AutonomousTutorPipelineExecutionDTO.
type AutonomousTutorPipelineExecutionDTO struct {
	// Course Data Transfer Object representing a course and its configuration.
	Course              CourseDTO               `json:"course"`
	Lecture             *PyrisLectureDTO        `json:"lecture"`
	Post                PostDTO                 `json:"post"`
	ProgrammingExercise *ProgrammingExerciseDTO `json:"programmingExercise"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings     PipelineExecutionSettingsDTO `json:"settings"`
	TextExercise *TextExerciseDTO             `json:"textExercise"`
	User         UserDTO                      `json:"user"`
}

// BuildLogEntryDTO defines model for BuildLogEntryDTO.
type BuildLogEntryDTO struct {
	Message   *string    `json:"message"`
	Timestamp *time.Time `json:"timestamp"`
}

// ChatPipelineExecutionDTO Data Transfer Object for chat pipeline execution
type ChatPipelineExecutionDTO struct {
	ChatHistory *[]PyrisMessage `json:"chatHistory,omitempty"`
	ChatMode    IrisChatMode    `json:"chatMode"`

	// Context Optional array of context objects (video/slides/combinedView) the student is currently viewing
	Context *[]ChatPipelineExecutionDTO_Context_Item `json:"context"`

	// Course Data Transfer Object representing a course and its configuration.
	Course                        CourseDTO                 `json:"course"`
	CustomInstructions            *string                   `json:"customInstructions"`
	Lecture                       *PyrisLectureDTO          `json:"lecture"`
	LectureUnitId                 *int                      `json:"lectureUnitId"`
	ProgrammingExercise           *ProgrammingExerciseDTO   `json:"programmingExercise"`
	ProgrammingExerciseSubmission *ProgrammingSubmissionDTO `json:"programmingExerciseSubmission"`
	SessionTitle                  *string                   `json:"sessionTitle"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings               PipelineExecutionSettingsDTO `json:"settings"`
	TextExercise           *TextExerciseDTO             `json:"textExercise"`
	TextExerciseSubmission *string                      `json:"textExerciseSubmission,omitempty"`
	User                   UserDTO                      `json:"user"`
}

// ChatPipelineExecutionDTO_Context_Item defines model for ChatPipelineExecutionDTO.context.Item.
type ChatPipelineExecutionDTO_Context_Item struct {
	union json.RawMessage
}

// CombinedViewContextDTO Context indicating the student is viewing a lecture unit in the combined
// view.
//
// Sent from Artemis as part of the optional context array. It nests an optional
// “slides“ and an optional “video“ object describing the student's current
// position; at least one of them is always present. Used for RAG filtering to
// scope retrieval to the specific lecture unit.
type CombinedViewContextDTO struct {
	Slides *SlidesContextDTO          `json:"slides"`
	Type   CombinedViewContextDTOType `json:"type"`
	Video  *VideoContextDTO           `json:"video"`
}

// CombinedViewContextDTOType defines model for CombinedViewContextDTO.Type.
type CombinedViewContextDTOType string

// CommunicationTutorSuggestionPipelineExecutionDTO defines model for CommunicationTutorSuggestionPipelineExecutionDTO.
type CommunicationTutorSuggestionPipelineExecutionDTO struct {
	ChatHistory *[]PyrisMessage `json:"chatHistory,omitempty"`

	// ChatMode Optional for tutor suggestions. These sessions have no chat mode in Artemis.
	ChatMode IrisChatMode `json:"chatMode,omitempty"`

	// Context Optional array of context objects (video/slides/combinedView) the student is currently viewing
	Context *[]CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item `json:"context"`

	// Course Data Transfer Object representing a course and its configuration.
	Course                        CourseDTO                 `json:"course"`
	CustomInstructions            *string                   `json:"customInstructions"`
	Lecture                       *PyrisLectureDTO          `json:"lecture"`
	LectureId                     *int                      `json:"lectureId"`
	LectureUnitId                 *int                      `json:"lectureUnitId"`
	Post                          PostDTO                   `json:"post"`
	ProgrammingExerciseDTO        *ProgrammingExerciseDTO   `json:"programmingExerciseDTO"`
	ProgrammingExerciseSubmission *ProgrammingSubmissionDTO `json:"programmingExerciseSubmission"`
	SessionTitle                  *string                   `json:"sessionTitle"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings               PipelineExecutionSettingsDTO `json:"settings"`
	Submission             *ProgrammingSubmissionDTO    `json:"submission"`
	TextExerciseDTO        *TextExerciseDTO             `json:"textExerciseDTO"`
	TextExerciseSubmission *string                      `json:"textExerciseSubmission,omitempty"`
	User                   UserDTO                      `json:"user"`
}

// CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item defines model for CommunicationTutorSuggestionPipelineExecutionDTO.context.Item.
type CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item struct {
	union json.RawMessage
}

// Competency Represents a competency with a title, description, and taxonomy level.
//
// Validates that the title contains no more than 4 words and that the selected taxonomy is valid.
type Competency struct {
	// Description Description of the competency as plain string. DO NOT RETURN A LIST OF STRINGS.
	Description string `json:"description"`

	// Taxonomy Selected taxonomy based on bloom's taxonomy
	Taxonomy CompetencyTaxonomy `json:"taxonomy"`

	// Title Title of the competency that contains no more than 4 words
	Title string `json:"title"`
}

// CompetencyDTO defines model for CompetencyDTO.
type CompetencyDTO struct {
	Description  *string             `json:"description"`
	ExerciseList *[]int              `json:"exerciseList"`
	Id           *int                `json:"id"`
	Optional     *bool               `json:"optional"`
	SoftDueDate  *time.Time          `json:"softDueDate"`
	Taxonomy     *CompetencyTaxonomy `json:"taxonomy"`
	Title        *string             `json:"title"`
}

// CompetencyExtractionPipelineExecutionDTO defines model for CompetencyExtractionPipelineExecutionDTO.
type CompetencyExtractionPipelineExecutionDTO struct {
	CourseDescription   string               `json:"courseDescription"`
	CurrentCompetencies *[]Competency        `json:"currentCompetencies,omitempty"`
	Execution           PipelineExecutionDTO `json:"execution"`

	// MaxN Maximum number of competencies to extract from the course description
	MaxN            *int                  `json:"maxN,omitempty"`
	TaxonomyOptions *[]CompetencyTaxonomy `json:"taxonomyOptions,omitempty"`
}

// CompetencyTaxonomy defines model for CompetencyTaxonomy.
type CompetencyTaxonomy string

// CourseDTO Data Transfer Object representing a course and its configuration.
type CourseDTO struct {
	Competencies                     *[]CompetencyDTO              `json:"competencies,omitempty"`
	DefaultProgrammingLanguage       *string                       `json:"defaultProgrammingLanguage"`
	Description                      *string                       `json:"description"`
	EndTime                          *time.Time                    `json:"endTime"`
	Exams                            *[]ExamDTO                    `json:"exams,omitempty"`
	Exercises                        *[]ExerciseWithSubmissionsDTO `json:"exercises,omitempty"`
	Id                               int                           `json:"id"`
	Lectures                         *[]PyrisLectureDTO            `json:"lectures,omitempty"`
	MaxComplaintTimeDays             *int                          `json:"maxComplaintTimeDays"`
	MaxComplaints                    *int                          `json:"maxComplaints"`
	MaxPoints                        *int                          `json:"maxPoints"`
	MaxRequestMoreFeedbackTimeDays   *int                          `json:"maxRequestMoreFeedbackTimeDays"`
	MaxTeamComplaints                *int                          `json:"maxTeamComplaints"`
	Name                             *string                       `json:"name"`
	PresentationScore                *int                          `json:"presentationScore"`
	StartTime                        *time.Time                    `json:"startTime"`
	StudentAnalyticsDashboardEnabled *bool                         `json:"studentAnalyticsDashboardEnabled,omitempty"`
}

// CourseInfo defines model for CourseInfo.
type CourseInfo struct {
	Id   int    `json:"id"`
	Name string `json:"name"`
}

// DifficultyLevel defines model for DifficultyLevel.
type DifficultyLevel string

// EntityCandidateDTO A pre-fetched SearchableEntities row, forwarded by Artemis.
//
// Artemis owns entity visibility (channel membership, exam assignment,
// role-dependent release rules live in its database), so it runs the
// filtered entity search and forwards the surviving candidates. Pyris only
// renders, reranks and gates them — it never queries the entity collection
// itself.
type EntityCandidateDTO struct {
	ChannelIsPublic     *bool      `json:"channelIsPublic"`
	CourseId            *int       `json:"courseId"`
	CourseName          *string    `json:"courseName"`
	Description         *string    `json:"description"`
	DueDate             *time.Time `json:"dueDate"`
	EndDate             *time.Time `json:"endDate"`
	EntityId            *int       `json:"entityId"`
	EntityType          string     `json:"entityType"`
	ExamEndDate         *time.Time `json:"examEndDate"`
	ExamStartDate       *time.Time `json:"examStartDate"`
	ExamVisibleDate     *time.Time `json:"examVisibleDate"`
	ExerciseType        *string    `json:"exerciseType"`
	FaqState            *string    `json:"faqState"`
	Link                *string    `json:"link"`
	MaxPoints           *float64   `json:"maxPoints"`
	Passage             *string    `json:"passage"`
	ProgrammingLanguage *string    `json:"programmingLanguage"`
	QuizDurationSeconds *int       `json:"quizDurationSeconds"`
	ReleaseDate         *time.Time `json:"releaseDate"`
	ShortName           *string    `json:"shortName"`
	StartDate           *time.Time `json:"startDate"`
	Title               *string    `json:"title"`
	UnitType            *string    `json:"unitType"`
	VisibleDate         *time.Time `json:"visibleDate"`
}

// EpisodeDTO defines model for EpisodeDTO.
type EpisodeDTO struct {
	EpisodeId string            `json:"episodeId"`
	Hints     *[]EpisodeHintDTO `json:"hints,omitempty"`
	IsNew     bool              `json:"isNew"`
}

// EpisodeHintDTO defines model for EpisodeHintDTO.
type EpisodeHintDTO struct {
	AtSessionS float64             `json:"atSessionS"`
	Level      EpisodeHintDTOLevel `json:"level"`
	Text       string              `json:"text"`
}

// EpisodeHintDTOLevel defines model for EpisodeHintDTO.Level.
type EpisodeHintDTOLevel string

// ExamDTO ExamDTO represents an exam with properties such as title, exam type, start date, end date, publish results date,
// and exam student review periods.
type ExamDTO struct {
	EndDate                *time.Time `json:"endDate"`
	ExamStudentReviewEnd   *time.Time `json:"examStudentReviewEnd"`
	ExamStudentReviewStart *time.Time `json:"examStudentReviewStart"`
	Id                     int        `json:"id"`
	IsTextExam             *bool      `json:"isTextExam,omitempty"`
	PublishResultsDate     *time.Time `json:"publishResultsDate"`
	StartDate              *time.Time `json:"startDate"`
	Title                  *string    `json:"title"`
}

// ExerciseMode defines model for ExerciseMode.
type ExerciseMode string

// ExerciseType The type of an exercise (e.g., programming, quiz, text).
type ExerciseType string

// ExerciseWithSubmissionsDTO ExerciseWithSubmissionsDTO represents an exercise along with its associated submissions and key metadata such as
// type, mode, points, dates, and difficulty level.
type ExerciseWithSubmissionsDTO struct {
	BonusPoints              *float64                `json:"bonusPoints"`
	DifficultyLevel          *DifficultyLevel        `json:"difficultyLevel"`
	DueDate                  *time.Time              `json:"dueDate"`
	Id                       int                     `json:"id"`
	InclusionMode            *IncludedInOverallScore `json:"inclusionMode"`
	MaxPoints                *float64                `json:"maxPoints"`
	Mode                     ExerciseMode            `json:"mode"`
	PresentationScoreEnabled *bool                   `json:"presentationScoreEnabled"`
	ProblemStatement         *string                 `json:"problemStatement"`
	ReleaseDate              *time.Time              `json:"releaseDate"`
	Submissions              *[]SimpleSubmissionDTO  `json:"submissions,omitempty"`
	Title                    string                  `json:"title"`

	// Type The type of an exercise (e.g., programming, quiz, text).
	Type ExerciseType `json:"type"`
	Url  *string      `json:"url"`
}

// FaqCensusDTO Every FAQ row of one Artemis instance, plus legacy rows without a base URL.
type FaqCensusDTO struct {
	Faqs []FaqCensusEntryDTO `json:"faqs"`
}

// FaqCensusEntryDTO What the index holds for one FAQ.
//
// Owned rows carry the asking instance's base URL. Legacy rows were written before FAQ rows
// carried a base URL, so their owner is unknown:
// Artemis replaces them when it pushes the FAQ, but never deletes them as orphans.
type FaqCensusEntryDTO struct {
	CourseId         int     `json:"courseId"`
	FaqId            int     `json:"faqId"`
	LegacyRowCount   int     `json:"legacyRowCount"`
	OwnedFingerprint *string `json:"ownedFingerprint"`
	OwnedRowCount    int     `json:"ownedRowCount"`
}

// FaqDTO An FAQ as Artemis sends it for ingestion and deletion.
//
// Artemis omits empty values, so an FAQ without an answer arrives without “questionAnswer“, and
// a deletion of an FAQ that no longer exists
// in Artemis carries only the ids. The fingerprint is sent by Artemis versions that reconcile FAQs
// and stored as the row's stamp.
type FaqDTO struct {
	ContentFingerprint *string `json:"contentFingerprint"`
	CourseDescription  *string `json:"courseDescription,omitempty"`
	CourseId           int     `json:"courseId"`
	CourseName         *string `json:"courseName,omitempty"`
	FaqId              int     `json:"faqId"`
	QuestionAnswer     *string `json:"questionAnswer,omitempty"`
	QuestionTitle      *string `json:"questionTitle,omitempty"`
}

// FaqDeletionExecutionDto defines model for FaqDeletionExecutionDto.
type FaqDeletionExecutionDto struct {
	// PyrisFaqWebhookDTO An FAQ as Artemis sends it for ingestion and deletion.
	//
	// Artemis omits empty values, so an FAQ without an answer arrives without ``questionAnswer``, and
	// a deletion of an FAQ that no longer exists
	// in Artemis carries only the ids. The fingerprint is sent by Artemis versions that reconcile FAQs
	// and stored as the row's stamp.
	PyrisFaqWebhookDTO FaqDTO `json:"pyrisFaqWebhookDTO"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings PipelineExecutionSettingsDTO `json:"settings"`
}

// FaqIngestionPipelineExecutionDto defines model for FaqIngestionPipelineExecutionDto.
type FaqIngestionPipelineExecutionDto struct {
	// PyrisFaqWebhookDTO An FAQ as Artemis sends it for ingestion and deletion.
	//
	// Artemis omits empty values, so an FAQ without an answer arrives without ``questionAnswer``, and
	// a deletion of an FAQ that no longer exists
	// in Artemis carries only the ids. The fingerprint is sent by Artemis versions that reconcile FAQs
	// and stored as the row's stamp.
	PyrisFaqWebhookDTO FaqDTO `json:"pyrisFaqWebhookDTO"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings PipelineExecutionSettingsDTO `json:"settings"`
}

// FeatureDTO defines model for FeatureDTO.
type FeatureDTO struct {
	Description string `json:"description"`
	Id          string `json:"id"`
	Name        string `json:"name"`
}

// FeedbackDTO One feedback item of a submission's latest result, as Artemis sends it.
type FeedbackDTO struct {
	Credits      float64 `json:"credits"`
	HasTestCase  *bool   `json:"hasTestCase"`
	Positive     *bool   `json:"positive"`
	TestCaseName *string `json:"testCaseName"`
	Text         *string `json:"text"`
}

// GlobalSearchRequestDTO Request DTO for the asynchronous global search answer pipeline.
type GlobalSearchRequestDTO struct {
	AccessContext    *AccessContext        `json:"accessContext"`
	CourseIds        *[]int                `json:"courseIds"`
	EntityCandidates *[]EntityCandidateDTO `json:"entityCandidates,omitempty"`
	ExcludeCourseIds *[]int                `json:"excludeCourseIds,omitempty"`
	Limit            *int                  `json:"limit,omitempty"`
	Query            string                `json:"query"`
	SearchesNothing  *bool                 `json:"searchesNothing,omitempty"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings PipelineExecutionSettingsDTO `json:"settings"`
}

// ImageMessageContentDTO defines model for ImageMessageContentDTO.
type ImageMessageContentDTO struct {
	PdfFile string  `json:"pdfFile"`
	Prompt  *string `json:"prompt"`
}

// IncludedInOverallScore defines model for IncludedInOverallScore.
type IncludedInOverallScore string

// InconsistencyCheckPipelineExecutionDTO defines model for InconsistencyCheckPipelineExecutionDTO.
type InconsistencyCheckPipelineExecutionDTO struct {
	Execution PipelineExecutionDTO `json:"execution"`

	// Exercise Data Transfer Object for representing programming exercises.
	// This DTO includes properties such as the programming language, repositories
	// for templates, solutions, and tests, as well as the problem statement, start and end dates,
	// maximum points, and recent changes (e.g., Git diffs).
	Exercise ProgrammingExerciseDTO `json:"exercise"`
}

// IngestionCensusDTO Index state for every lecture unit of one course.
//
// Units appear when ANY collection holds rows for them, so orphaned content
// whose unit row is gone is still visible to the caller.
type IngestionCensusDTO struct {
	CourseId               int                      `json:"courseId"`
	CurrentPipelineVersion *int                     `json:"currentPipelineVersion"`
	Truncated              bool                     `json:"truncated"`
	Units                  []IngestionCensusUnitDTO `json:"units"`
}

// IngestionCensusUnitDTO Aggregated index state for one lecture unit.
type IngestionCensusUnitDTO struct {
	ChunkCount         int      `json:"chunkCount"`
	ChunkPageMax       *int     `json:"chunkPageMax"`
	ChunkPageMin       *int     `json:"chunkPageMin"`
	ChunkVersionMax    *int     `json:"chunkVersionMax"`
	ChunkVersionMin    *int     `json:"chunkVersionMin"`
	ContentFingerprint *string  `json:"contentFingerprint"`
	CourseLanguage     *string  `json:"courseLanguage"`
	ExpectedChunkCount *int     `json:"expectedChunkCount"`
	GenerationCount    int      `json:"generationCount"`
	LectureId          *int     `json:"lectureId"`
	LectureUnitId      int      `json:"lectureUnitId"`
	MissingPageCount   int      `json:"missingPageCount"`
	NullDisplayCount   int      `json:"nullDisplayCount"`
	PipelineVersion    *int     `json:"pipelineVersion"`
	QualityScore       *float64 `json:"qualityScore"`
	SegmentCount       int      `json:"segmentCount"`
	SegmentPageMax     *int     `json:"segmentPageMax"`
	SegmentPageMin     *int     `json:"segmentPageMin"`
	TranscriptionCount int      `json:"transcriptionCount"`
	Truncated          bool     `json:"truncated"`
	UnitRowCount       int      `json:"unitRowCount"`
}

// IngestionPipelineExecutionDto A lecture ingestion job returned by the Artemis worker claim operation.
type IngestionPipelineExecutionDto struct {
	LectureUnitId *int `json:"lectureUnitId,omitempty"`

	// PyrisLectureUnit DTO for lecture unit ingestion webhooks.
	//
	// Mirrors the Artemis PyrisLectureUnitWebhookDTO structure.
	// Used for ingestion and deletion pipelines.
	PyrisLectureUnit LectureUnitPageDTO `json:"pyrisLectureUnit"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings PipelineExecutionSettingsDTO `json:"settings"`
}

// IngestionStateResponseDTO defines model for IngestionStateResponseDTO.
type IngestionStateResponseDTO struct {
	State IngestionStateResponseDTOState `json:"state"`
}

// IngestionStateResponseDTOState defines model for IngestionStateResponseDTO.State.
type IngestionStateResponseDTOState string

// IrisChatMode defines model for IrisChatMode.
type IrisChatMode string

// IrisHealthResponse Overall health response, including all module statuses.
type IrisHealthResponse struct {
	BootId    string                  `json:"bootId"`
	IsHealthy bool                    `json:"isHealthy"`
	Modules   map[string]ModuleStatus `json:"modules"`

	// Version Release or commit the running image was built from.
	Version *string `json:"version,omitempty"`
}

// IrisMessageRole defines model for IrisMessageRole.
type IrisMessageRole string

// JsonMessageContentDTO defines model for JsonMessageContentDTO.
type JsonMessageContentDTO struct {
	JsonContent JsonMessageContentDTO_JsonContent `json:"jsonContent"`
}

// JsonMessageContentDTOJsonContent0 defines model for JsonMessageContentDTO.JsonContent.0.
type JsonMessageContentDTOJsonContent0 = string

// JsonMessageContentDTOJsonContent1 defines model for JsonMessageContentDTO.JsonContent.1.
type JsonMessageContentDTOJsonContent1 map[string]any

// JsonMessageContentDTO_JsonContent defines model for JsonMessageContentDTO.JsonContent.
type JsonMessageContentDTO_JsonContent struct {
	union json.RawMessage
}

// LectureInfo defines model for LectureInfo.
type LectureInfo struct {
	Id   int    `json:"id"`
	Name string `json:"name"`
}

// LectureSearchRequestDTO Request DTO for the synchronous lecture search endpoint.
type LectureSearchRequestDTO struct {
	AccessContext    *AccessContext `json:"accessContext"`
	ArtemisBaseUrl   string         `json:"artemisBaseUrl"`
	CourseIds        *[]int         `json:"courseIds"`
	ExcludeCourseIds *[]int         `json:"excludeCourseIds,omitempty"`
	Limit            *int           `json:"limit,omitempty"`
	Query            string         `json:"query"`

	// Selection AI mode selected by the user. Older callers and course maintenance omit this field and use the default models.
	Selection *LectureSearchRequestDTOSelection `json:"selection,omitempty"`
}

// LectureSearchRequestDTOSelection AI mode selected by the user. Older callers and course maintenance omit this field and use the default models.
type LectureSearchRequestDTOSelection string

// LectureSearchResultDTO defines model for LectureSearchResultDTO.
type LectureSearchResultDTO struct {
	Course  CourseInfo  `json:"course"`
	Lecture LectureInfo `json:"lecture"`

	// LectureUnit Metadata for a lecture unit returned in search results.
	LectureUnit LectureUnitInfo `json:"lectureUnit"`
	Snippet     string          `json:"snippet"`
}

// LectureUnitInfo Metadata for a lecture unit returned in search results.
type LectureUnitInfo struct {
	DisplayMeta *string        `json:"displayMeta"`
	Id          int            `json:"id"`
	Link        string         `json:"link"`
	Name        string         `json:"name"`
	PageNumber  int            `json:"pageNumber"`
	QueryParams map[string]any `json:"queryParams"`
	SourceType  string         `json:"sourceType"`
}

// LectureUnitMetadataUpdateDTO Lightweight lecture-unit metadata payload sent by Artemis.
type LectureUnitMetadataUpdateDTO struct {
	BaseUrl           string  `json:"baseUrl"`
	CourseDescription *string `json:"courseDescription,omitempty"`
	CourseId          int     `json:"courseId"`
	CourseName        *string `json:"courseName,omitempty"`
	LectureId         int     `json:"lectureId"`
	LectureName       *string `json:"lectureName,omitempty"`
	LectureUnitId     int     `json:"lectureUnitId"`
	LectureUnitLink   *string `json:"lectureUnitLink,omitempty"`
	LectureUnitName   *string `json:"lectureUnitName,omitempty"`
	VideoLink         *string `json:"videoLink,omitempty"`
}

// LectureUnitPageDTO DTO for lecture unit ingestion webhooks.
//
// Mirrors the Artemis PyrisLectureUnitWebhookDTO structure.
// Used for ingestion and deletion pipelines.
type LectureUnitPageDTO struct {
	AttachmentVersion  *int              `json:"attachmentVersion,omitempty"`
	ContentFingerprint *string           `json:"contentFingerprint"`
	CourseDescription  *string           `json:"courseDescription,omitempty"`
	CourseId           int               `json:"courseId"`
	CourseLanguage     *string           `json:"courseLanguage"`
	CourseName         *string           `json:"courseName,omitempty"`
	DisplayPageNumbers *[]int            `json:"displayPageNumbers"`
	ForceReingest      *bool             `json:"forceReingest,omitempty"`
	LectureId          int               `json:"lectureId"`
	LectureName        *string           `json:"lectureName,omitempty"`
	LectureUnitId      int               `json:"lectureUnitId"`
	LectureUnitLink    *string           `json:"lectureUnitLink,omitempty"`
	LectureUnitName    *string           `json:"lectureUnitName,omitempty"`
	PdfFile            *string           `json:"pdfFile,omitempty"`
	Transcription      *TranscriptionDTO `json:"transcription,omitempty"`
	VideoLink          *string           `json:"videoLink,omitempty"`
	VideoSourceType    *VideoSourceType  `json:"videoSourceType"`
}

// LectureUnitVisibilityUpdateDTO Lightweight lecture-unit visibility payload sent by Artemis.
type LectureUnitVisibilityUpdateDTO struct {
	BaseUrl       string                `json:"baseUrl"`
	CourseId      int                   `json:"courseId"`
	LectureId     int                   `json:"lectureId"`
	LectureUnitId int                   `json:"lectureUnitId"`
	ReleaseDate   *time.Time            `json:"releaseDate"`
	Slides        *[]SlideVisibilityDTO `json:"slides,omitempty"`
}

// LecturesDeletionExecutionDto defines model for LecturesDeletionExecutionDto.
type LecturesDeletionExecutionDto struct {
	PyrisLectureUnits []LectureUnitPageDTO `json:"pyrisLectureUnits"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings PipelineExecutionSettingsDTO `json:"settings"`
}

// ModuleStatus Represents the health status of a single module.
type ModuleStatus struct {
	Error    *string       `json:"error"`
	MetaData *string       `json:"metaData"`
	Status   ServiceStatus `json:"status"`
}

// PipelineEnum PipelineEnum defines the enumeration of various IRIS pipelines used throughout the application.
type PipelineEnum string

// PipelineExecutionDTO defines model for PipelineExecutionDTO.
type PipelineExecutionDTO struct {
	// Settings The settings Artemis sends with every pipeline run.
	Settings PipelineExecutionSettingsDTO `json:"settings"`
}

// PipelineExecutionSettingsDTO The settings Artemis sends with every pipeline run.
type PipelineExecutionSettingsDTO struct {
	ArtemisBaseUrl      string                                    `json:"artemisBaseUrl"`
	AuthenticationToken Credential                                `json:"authenticationToken,omitempty"`
	RunId               *string                                   `json:"runId"`
	Selection           *string                                   `json:"selection,omitempty"`
	StreamResponse      *bool                                     `json:"streamResponse,omitempty"`
	SupportLevel        *PipelineExecutionSettingsDTOSupportLevel `json:"supportLevel,omitempty"`
	Variant             *string                                   `json:"variant,omitempty"`
}

// PipelineExecutionSettingsDTOSupportLevel defines model for PipelineExecutionSettingsDTO.SupportLevel.
type PipelineExecutionSettingsDTOSupportLevel string

// PostDTO defines model for PostDTO.
type PostDTO struct {
	Answers *[]AnswerPostDTO `json:"answers,omitempty"`
	Content string           `json:"content"`
	Id      int              `json:"id"`
	UserID  int              `json:"userID"`
}

// ProgrammingExerciseDTO Data Transfer Object for representing programming exercises.
// This DTO includes properties such as the programming language, repositories
// for templates, solutions, and tests, as well as the problem statement, start and end dates,
// maximum points, and recent changes (e.g., Git diffs).
type ProgrammingExerciseDTO struct {
	EndDate             *time.Time `json:"endDate"`
	Id                  int        `json:"id"`
	MaxPoints           *float64   `json:"maxPoints"`
	ProblemStatement    *string    `json:"problemStatement"`
	ProgrammingLanguage *string    `json:"programmingLanguage"`

	// RecentChanges Git diff of the recent changes
	RecentChanges      *string            `json:"recentChanges"`
	SolutionRepository *map[string]string `json:"solutionRepository,omitempty"`
	StartDate          *time.Time         `json:"startDate"`
	TemplateRepository *map[string]string `json:"templateRepository,omitempty"`
	TestRepository     *map[string]string `json:"testRepository,omitempty"`
	Title              *string            `json:"title,omitempty"`
}

// ProgrammingSubmissionDTO A student's programming submission, including both the live working copy and the last submitted code.
type ProgrammingSubmissionDTO struct {
	BuildFailed                  bool                `json:"buildFailed"`
	BuildLogEntries              *[]BuildLogEntryDTO `json:"buildLogEntries,omitempty"`
	Date                         *time.Time          `json:"date"`
	Id                           int                 `json:"id"`
	IsPractice                   bool                `json:"isPractice"`
	LatestResult                 *ResultDTO          `json:"latestResult"`
	Repository                   *map[string]string  `json:"repository,omitempty"`
	SubmittedRepository          *map[string]string  `json:"submittedRepository,omitempty"`
	SubmittedRepositoryAvailable *bool               `json:"submittedRepositoryAvailable,omitempty"`
}

// PyrisLectureDTO DTO for lecture data in chat pipelines.
//
// Mirrors the Artemis PyrisLectureDTO structure exactly.
type PyrisLectureDTO struct {
	Description *string                `json:"description"`
	EndDate     *time.Time             `json:"endDate"`
	Id          int                    `json:"id"`
	StartDate   *time.Time             `json:"startDate"`
	Title       *string                `json:"title"`
	Units       *[]PyrisLectureUnitDTO `json:"units,omitempty"`
}

// PyrisLectureUnitDTO DTO for lecture unit data in chat pipelines.
//
// Mirrors the Artemis PyrisLectureUnitDTO structure exactly.
// Used in PyrisLectureDTO.units for lecture chat pipeline execution.
type PyrisLectureUnitDTO struct {
	AttachmentVersion *int       `json:"attachmentVersion"`
	CourseId          int        `json:"courseId"`
	LectureId         int        `json:"lectureId"`
	LectureUnitId     int        `json:"lectureUnitId"`
	Name              *string    `json:"name"`
	ReleaseDate       *time.Time `json:"releaseDate"`
}

// PyrisMessage A single message exchanged with an LLM, with optional token metadata.
type PyrisMessage struct {
	Contents *[]PyrisMessage_Contents_Item `json:"contents,omitempty"`
	Id       *int                          `json:"id"`
	Sender   IrisMessageRole               `json:"sender"`
	SentAt   *time.Time                    `json:"sentAt"`

	// TokenUsage Token usage data transfer object
	//
	// ``num_input_tokens`` is the full prompt size. The cached and cache-write
	// counts are the parts of it the provider read from or wrote to its prompt
	// cache; they are billed at their own rates, the rest at the input rate.
	TokenUsage *TokenUsageDTO `json:"token_usage,omitempty"`
}

// PyrisMessage_Contents_Item defines model for PyrisMessage.contents.Item.
type PyrisMessage_Contents_Item struct {
	union json.RawMessage
}

// RateLimitError defines model for RateLimitError.
type RateLimitError struct {
	Detail struct {
		ErrorMessage string `json:"errorMessage"`
	} `json:"detail"`
}

// RequestError defines model for RequestError.
type RequestError struct {
	Detail RequestError_Detail `json:"detail"`
}

// RequestErrorDetail0 defines model for RequestError.Detail.0.
type RequestErrorDetail0 struct {
	ErrorMessage string `json:"errorMessage"`
	Type         string `json:"type"`
}

// RequestErrorDetail1 defines model for RequestError.Detail.1.
type RequestErrorDetail1 = string

// RequestError_Detail defines model for RequestError.Detail.
type RequestError_Detail struct {
	union json.RawMessage
}

// ResultDTO defines model for ResultDTO.
type ResultDTO struct {
	CompletionDate *time.Time     `json:"completionDate"`
	Feedbacks      *[]FeedbackDTO `json:"feedbacks,omitempty"`
	Successful     *bool          `json:"successful,omitempty"`
}

// RewritingPipelineExecutionDTO defines model for RewritingPipelineExecutionDTO.
type RewritingPipelineExecutionDTO struct {
	CourseId      int                  `json:"courseId"`
	Execution     PipelineExecutionDTO `json:"execution"`
	ToBeRewritten string               `json:"toBeRewritten"`
}

// ServiceStatus defines model for ServiceStatus.
type ServiceStatus string

// SimpleSubmissionDTO defines model for SimpleSubmissionDTO.
type SimpleSubmissionDTO struct {
	Score     *float64   `json:"score"`
	Timestamp *time.Time `json:"timestamp"`
}

// SlideVisibilityDTO Visibility state for one PDF slide.
type SlideVisibilityDTO struct {
	HiddenUntil *time.Time `json:"hiddenUntil"`
	SlideNumber int        `json:"slideNumber"`
}

// SlidesContextDTO Context about a slides/PDF lecture unit the student is currently viewing.
//
// Sent from Artemis as part of the optional context array.
type SlidesContextDTO struct {
	LectureUnitId int                  `json:"lectureUnitId"`
	Page          int                  `json:"page"`
	Type          SlidesContextDTOType `json:"type"`
}

// SlidesContextDTOType defines model for SlidesContextDTO.Type.
type SlidesContextDTOType string

// StruggleAlert defines model for StruggleAlert.
type StruggleAlert struct {
	BoundaryTypes   []StruggleAlertBoundaryTypes `json:"boundaryTypes"`
	InGrace         bool                         `json:"inGrace"`
	InWarmup        bool                         `json:"inWarmup"`
	Path            StruggleAlertPath            `json:"path"`
	PrimaryBoundary StruggleAlertPrimaryBoundary `json:"primaryBoundary"`
	Severity        float64                      `json:"severity"`
	TSessionS       float64                      `json:"tSessionS"`
}

// StruggleAlertBoundaryTypes defines model for StruggleAlert.BoundaryTypes.
type StruggleAlertBoundaryTypes string

// StruggleAlertPath defines model for StruggleAlert.Path.
type StruggleAlertPath string

// StruggleAlertPrimaryBoundary defines model for StruggleAlert.PrimaryBoundary.
type StruggleAlertPrimaryBoundary string

// StruggleInterventionPipelineExecutionDTO Execution payload for the struggle-intervention pipeline: the struggle
// signal plus the optional exercise/submission/history context to gate on.
type StruggleInterventionPipelineExecutionDTO struct {
	ChatHistory                   *[]PyrisMessage                                          `json:"chatHistory,omitempty"`
	Course                        *CourseDTO                                               `json:"course"`
	Episode                       *EpisodeDTO                                              `json:"episode"`
	Intent                        *StruggleInterventionPipelineExecutionDTOIntent          `json:"intent,omitempty"`
	ProactivityMode               *StruggleInterventionPipelineExecutionDTOProactivityMode `json:"proactivity_mode,omitempty"`
	ProgrammingExercise           *ProgrammingExerciseDTO                                  `json:"programmingExercise"`
	ProgrammingExerciseSubmission *ProgrammingSubmissionDTO                                `json:"programmingExerciseSubmission"`

	// Settings The settings Artemis sends with every pipeline run.
	Settings       PipelineExecutionSettingsDTO `json:"settings"`
	StruggleSignal StruggleSignal               `json:"struggleSignal"`
	User           *UserDTO                     `json:"user"`
}

// StruggleInterventionPipelineExecutionDTOIntent defines model for StruggleInterventionPipelineExecutionDTO.Intent.
type StruggleInterventionPipelineExecutionDTOIntent string

// StruggleInterventionPipelineExecutionDTOProactivityMode defines model for StruggleInterventionPipelineExecutionDTO.ProactivityMode.
type StruggleInterventionPipelineExecutionDTOProactivityMode string

// StruggleSignal defines model for StruggleSignal.
type StruggleSignal struct {
	Alert          StruggleAlert  `json:"alert"`
	SessionSeconds float64        `json:"sessionSeconds"`
	Trajectory     []StruggleTick `json:"trajectory"`
}

// StruggleTick One 10-s engine tick of the severity (sBase) trajectory.
type StruggleTick struct {
	S float64 `json:"s"`
	T float64 `json:"t"`
}

// TextExerciseDTO defines model for TextExerciseDTO.
type TextExerciseDTO struct {
	EndDate          *time.Time `json:"endDate"`
	ExampleSolution  *string    `json:"exampleSolution"`
	Id               int        `json:"id"`
	ProblemStatement *string    `json:"problemStatement"`
	StartDate        *time.Time `json:"startDate"`
	Title            *string    `json:"title,omitempty"`
}

// TextMessageContentDTO defines model for TextMessageContentDTO.
type TextMessageContentDTO struct {
	TextContent *string `json:"textContent,omitempty"`
}

// TokenUsageDTO Token usage data transfer object
//
// “num_input_tokens“ is the full prompt size. The cached and cache-write
// counts are the parts of it the provider read from or wrote to its prompt
// cache; they are billed at their own rates, the rest at the input rate.
type TokenUsageDTO struct {
	CostPerMillionCacheWriteInputToken *float64 `json:"costPerMillionCacheWriteInputToken,omitempty"`
	CostPerMillionCachedInputToken     *float64 `json:"costPerMillionCachedInputToken,omitempty"`
	CostPerMillionInputToken           *float64 `json:"costPerMillionInputToken,omitempty"`
	CostPerMillionOutputToken          *float64 `json:"costPerMillionOutputToken,omitempty"`
	Model                              *string  `json:"model,omitempty"`
	NumCacheWriteInputTokens           *int     `json:"numCacheWriteInputTokens,omitempty"`
	NumCachedInputTokens               *int     `json:"numCachedInputTokens,omitempty"`
	NumInputTokens                     *int     `json:"numInputTokens,omitempty"`
	NumOutputTokens                    *int     `json:"numOutputTokens,omitempty"`

	// PipelineId PipelineEnum defines the enumeration of various IRIS pipelines used throughout the application.
	PipelineId   *PipelineEnum `json:"pipelineId,omitempty"`
	TotalCostUsd *float64      `json:"totalCostUsd"`
}

// ToolMessageContentDTO defines model for ToolMessageContentDTO.
type ToolMessageContentDTO struct {
	ToolCallId  string  `json:"toolCallId"`
	ToolContent string  `json:"toolContent"`
	ToolName    *string `json:"toolName"`
}

// TranscriptionDTO defines model for TranscriptionDTO.
type TranscriptionDTO struct {
	Language *string                    `json:"language,omitempty"`
	Segments *[]TranscriptionSegmentDTO `json:"segments"`
}

// TranscriptionSegmentDTO defines model for TranscriptionSegmentDTO.
type TranscriptionSegmentDTO struct {
	EndTime     float64 `json:"endTime"`
	SlideNumber *int    `json:"slideNumber,omitempty"`
	StartTime   float64 `json:"startTime"`
	Text        string  `json:"text"`
}

// UserDTO defines model for UserDTO.
type UserDTO struct {
	FirstName *string `json:"firstName"`
	Id        int     `json:"id"`
	LangKey   *string `json:"langKey,omitempty"`
	LastName  *string `json:"lastName"`
}

// ValidationError defines model for ValidationError.
type ValidationError struct {
	Data       *any                      `json:"data"`
	Message    string                    `json:"message"`
	StatusCode ValidationErrorStatusCode `json:"status_code"`
}

// ValidationErrorStatusCode defines model for ValidationError.StatusCode.
type ValidationErrorStatusCode int

// VideoContextDTO Context about a video lecture unit the student is currently viewing.
//
// Sent from Artemis as part of the optional context array.
type VideoContextDTO struct {
	LectureUnitId int                 `json:"lectureUnitId"`
	Timestamp     float64             `json:"timestamp"`
	Type          VideoContextDTOType `json:"type"`
}

// VideoContextDTOType defines model for VideoContextDTO.Type.
type VideoContextDTOType string

// VideoSourceType How a lecture video is hosted, driving download-step selection.
//
// Backward compatibility: missing / null on the wire is treated as TUM_LIVE
// by consumers so that older Artemis deployments continue to work.
type VideoSourceType string

// Forbidden defines model for Forbidden.
type Forbidden = RequestError

// InvalidRequest defines model for InvalidRequest.
type InvalidRequest = ValidationError

// InvalidVariant defines model for InvalidVariant.
type InvalidVariant = RequestError

// MissingKey defines model for MissingKey.
type MissingKey = RequestError

// FaqIngestionStateParams defines parameters for FaqIngestionState.
type FaqIngestionStateParams struct {
	BaseUrl string `form:"base_url" json:"base_url"`
}

// IngestionCensusParams defines parameters for IngestionCensus.
type IngestionCensusParams struct {
	BaseUrl string `form:"base_url" json:"base_url"`
}

// LectureIngestionStateParams defines parameters for LectureIngestionState.
type LectureIngestionStateParams struct {
	BaseUrl string `form:"base_url" json:"base_url"`
}

// FaqCensusParams defines parameters for FaqCensus.
type FaqCensusParams struct {
	BaseUrl string `form:"base_url" json:"base_url"`
}

// HealthParams defines parameters for Health.
type HealthParams struct {
	XArtemisBaseUrl *string `json:"X-Artemis-Base-Url,omitempty"`
}

// RunChatParams defines parameters for RunChat.
type RunChatParams struct {
	// Event Event query parameter
	Event *string `form:"event,omitempty" json:"event,omitempty"`
}

// RunAutonomousTutorJSONRequestBody defines body for RunAutonomousTutor for application/json ContentType.
type RunAutonomousTutorJSONRequestBody = AutonomousTutorPipelineExecutionDTO

// RunChatJSONRequestBody defines body for RunChat for application/json ContentType.
type RunChatJSONRequestBody = ChatPipelineExecutionDTO

// RunCompetencyExtractionJSONRequestBody defines body for RunCompetencyExtraction for application/json ContentType.
type RunCompetencyExtractionJSONRequestBody = CompetencyExtractionPipelineExecutionDTO

// RunGlobalSearchJSONRequestBody defines body for RunGlobalSearch for application/json ContentType.
type RunGlobalSearchJSONRequestBody = GlobalSearchRequestDTO

// RunInconsistencyCheckJSONRequestBody defines body for RunInconsistencyCheck for application/json ContentType.
type RunInconsistencyCheckJSONRequestBody = InconsistencyCheckPipelineExecutionDTO

// RunRewritingJSONRequestBody defines body for RunRewriting for application/json ContentType.
type RunRewritingJSONRequestBody = RewritingPipelineExecutionDTO

// RunStruggleInterventionJSONRequestBody defines body for RunStruggleIntervention for application/json ContentType.
type RunStruggleInterventionJSONRequestBody = StruggleInterventionPipelineExecutionDTO

// RunTutorSuggestionJSONRequestBody defines body for RunTutorSuggestion for application/json ContentType.
type RunTutorSuggestionJSONRequestBody = CommunicationTutorSuggestionPipelineExecutionDTO

// SearchLecturesJSONRequestBody defines body for SearchLectures for application/json ContentType.
type SearchLecturesJSONRequestBody = LectureSearchRequestDTO

// DeleteFaqsJSONRequestBody defines body for DeleteFaqs for application/json ContentType.
type DeleteFaqsJSONRequestBody = FaqDeletionExecutionDto

// IngestFaqJSONRequestBody defines body for IngestFaq for application/json ContentType.
type IngestFaqJSONRequestBody = FaqIngestionPipelineExecutionDto

// DeleteLecturesJSONRequestBody defines body for DeleteLectures for application/json ContentType.
type DeleteLecturesJSONRequestBody = LecturesDeletionExecutionDto

// UpdateLectureMetadataJSONRequestBody defines body for UpdateLectureMetadata for application/json ContentType.
type UpdateLectureMetadataJSONRequestBody = LectureUnitMetadataUpdateDTO

// UpdateLectureVisibilityJSONRequestBody defines body for UpdateLectureVisibility for application/json ContentType.
type UpdateLectureVisibilityJSONRequestBody = LectureUnitVisibilityUpdateDTO

// AsVideoContextDTO returns the union data inside the ChatPipelineExecutionDTO_Context_Item as a VideoContextDTO
func (t ChatPipelineExecutionDTO_Context_Item) AsVideoContextDTO() (VideoContextDTO, error) {
	var body VideoContextDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromVideoContextDTO overwrites any union data inside the ChatPipelineExecutionDTO_Context_Item as the provided VideoContextDTO
func (t *ChatPipelineExecutionDTO_Context_Item) FromVideoContextDTO(v VideoContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeVideoContextDTO performs a merge with any union data inside the ChatPipelineExecutionDTO_Context_Item, using the provided VideoContextDTO
func (t *ChatPipelineExecutionDTO_Context_Item) MergeVideoContextDTO(v VideoContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsSlidesContextDTO returns the union data inside the ChatPipelineExecutionDTO_Context_Item as a SlidesContextDTO
func (t ChatPipelineExecutionDTO_Context_Item) AsSlidesContextDTO() (SlidesContextDTO, error) {
	var body SlidesContextDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromSlidesContextDTO overwrites any union data inside the ChatPipelineExecutionDTO_Context_Item as the provided SlidesContextDTO
func (t *ChatPipelineExecutionDTO_Context_Item) FromSlidesContextDTO(v SlidesContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeSlidesContextDTO performs a merge with any union data inside the ChatPipelineExecutionDTO_Context_Item, using the provided SlidesContextDTO
func (t *ChatPipelineExecutionDTO_Context_Item) MergeSlidesContextDTO(v SlidesContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsCombinedViewContextDTO returns the union data inside the ChatPipelineExecutionDTO_Context_Item as a CombinedViewContextDTO
func (t ChatPipelineExecutionDTO_Context_Item) AsCombinedViewContextDTO() (CombinedViewContextDTO, error) {
	var body CombinedViewContextDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromCombinedViewContextDTO overwrites any union data inside the ChatPipelineExecutionDTO_Context_Item as the provided CombinedViewContextDTO
func (t *ChatPipelineExecutionDTO_Context_Item) FromCombinedViewContextDTO(v CombinedViewContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeCombinedViewContextDTO performs a merge with any union data inside the ChatPipelineExecutionDTO_Context_Item, using the provided CombinedViewContextDTO
func (t *ChatPipelineExecutionDTO_Context_Item) MergeCombinedViewContextDTO(v CombinedViewContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

func (t ChatPipelineExecutionDTO_Context_Item) MarshalJSON() ([]byte, error) {
	b, err := t.union.MarshalJSON()
	return b, err
}

func (t *ChatPipelineExecutionDTO_Context_Item) UnmarshalJSON(b []byte) error {
	err := t.union.UnmarshalJSON(b)
	return err
}

// AsVideoContextDTO returns the union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item as a VideoContextDTO
func (t CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) AsVideoContextDTO() (VideoContextDTO, error) {
	var body VideoContextDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromVideoContextDTO overwrites any union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item as the provided VideoContextDTO
func (t *CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) FromVideoContextDTO(v VideoContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeVideoContextDTO performs a merge with any union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item, using the provided VideoContextDTO
func (t *CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) MergeVideoContextDTO(v VideoContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsSlidesContextDTO returns the union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item as a SlidesContextDTO
func (t CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) AsSlidesContextDTO() (SlidesContextDTO, error) {
	var body SlidesContextDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromSlidesContextDTO overwrites any union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item as the provided SlidesContextDTO
func (t *CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) FromSlidesContextDTO(v SlidesContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeSlidesContextDTO performs a merge with any union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item, using the provided SlidesContextDTO
func (t *CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) MergeSlidesContextDTO(v SlidesContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsCombinedViewContextDTO returns the union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item as a CombinedViewContextDTO
func (t CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) AsCombinedViewContextDTO() (CombinedViewContextDTO, error) {
	var body CombinedViewContextDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromCombinedViewContextDTO overwrites any union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item as the provided CombinedViewContextDTO
func (t *CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) FromCombinedViewContextDTO(v CombinedViewContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeCombinedViewContextDTO performs a merge with any union data inside the CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item, using the provided CombinedViewContextDTO
func (t *CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) MergeCombinedViewContextDTO(v CombinedViewContextDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

func (t CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) MarshalJSON() ([]byte, error) {
	b, err := t.union.MarshalJSON()
	return b, err
}

func (t *CommunicationTutorSuggestionPipelineExecutionDTO_Context_Item) UnmarshalJSON(b []byte) error {
	err := t.union.UnmarshalJSON(b)
	return err
}

// AsJsonMessageContentDTOJsonContent0 returns the union data inside the JsonMessageContentDTO_JsonContent as a JsonMessageContentDTOJsonContent0
func (t JsonMessageContentDTO_JsonContent) AsJsonMessageContentDTOJsonContent0() (JsonMessageContentDTOJsonContent0, error) {
	var body JsonMessageContentDTOJsonContent0
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromJsonMessageContentDTOJsonContent0 overwrites any union data inside the JsonMessageContentDTO_JsonContent as the provided JsonMessageContentDTOJsonContent0
func (t *JsonMessageContentDTO_JsonContent) FromJsonMessageContentDTOJsonContent0(v JsonMessageContentDTOJsonContent0) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeJsonMessageContentDTOJsonContent0 performs a merge with any union data inside the JsonMessageContentDTO_JsonContent, using the provided JsonMessageContentDTOJsonContent0
func (t *JsonMessageContentDTO_JsonContent) MergeJsonMessageContentDTOJsonContent0(v JsonMessageContentDTOJsonContent0) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsJsonMessageContentDTOJsonContent1 returns the union data inside the JsonMessageContentDTO_JsonContent as a JsonMessageContentDTOJsonContent1
func (t JsonMessageContentDTO_JsonContent) AsJsonMessageContentDTOJsonContent1() (JsonMessageContentDTOJsonContent1, error) {
	var body JsonMessageContentDTOJsonContent1
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromJsonMessageContentDTOJsonContent1 overwrites any union data inside the JsonMessageContentDTO_JsonContent as the provided JsonMessageContentDTOJsonContent1
func (t *JsonMessageContentDTO_JsonContent) FromJsonMessageContentDTOJsonContent1(v JsonMessageContentDTOJsonContent1) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeJsonMessageContentDTOJsonContent1 performs a merge with any union data inside the JsonMessageContentDTO_JsonContent, using the provided JsonMessageContentDTOJsonContent1
func (t *JsonMessageContentDTO_JsonContent) MergeJsonMessageContentDTOJsonContent1(v JsonMessageContentDTOJsonContent1) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

func (t JsonMessageContentDTO_JsonContent) MarshalJSON() ([]byte, error) {
	b, err := t.union.MarshalJSON()
	return b, err
}

func (t *JsonMessageContentDTO_JsonContent) UnmarshalJSON(b []byte) error {
	err := t.union.UnmarshalJSON(b)
	return err
}

// AsTextMessageContentDTO returns the union data inside the PyrisMessage_Contents_Item as a TextMessageContentDTO
func (t PyrisMessage_Contents_Item) AsTextMessageContentDTO() (TextMessageContentDTO, error) {
	var body TextMessageContentDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromTextMessageContentDTO overwrites any union data inside the PyrisMessage_Contents_Item as the provided TextMessageContentDTO
func (t *PyrisMessage_Contents_Item) FromTextMessageContentDTO(v TextMessageContentDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeTextMessageContentDTO performs a merge with any union data inside the PyrisMessage_Contents_Item, using the provided TextMessageContentDTO
func (t *PyrisMessage_Contents_Item) MergeTextMessageContentDTO(v TextMessageContentDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsImageMessageContentDTO returns the union data inside the PyrisMessage_Contents_Item as a ImageMessageContentDTO
func (t PyrisMessage_Contents_Item) AsImageMessageContentDTO() (ImageMessageContentDTO, error) {
	var body ImageMessageContentDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromImageMessageContentDTO overwrites any union data inside the PyrisMessage_Contents_Item as the provided ImageMessageContentDTO
func (t *PyrisMessage_Contents_Item) FromImageMessageContentDTO(v ImageMessageContentDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeImageMessageContentDTO performs a merge with any union data inside the PyrisMessage_Contents_Item, using the provided ImageMessageContentDTO
func (t *PyrisMessage_Contents_Item) MergeImageMessageContentDTO(v ImageMessageContentDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsJsonMessageContentDTO returns the union data inside the PyrisMessage_Contents_Item as a JsonMessageContentDTO
func (t PyrisMessage_Contents_Item) AsJsonMessageContentDTO() (JsonMessageContentDTO, error) {
	var body JsonMessageContentDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromJsonMessageContentDTO overwrites any union data inside the PyrisMessage_Contents_Item as the provided JsonMessageContentDTO
func (t *PyrisMessage_Contents_Item) FromJsonMessageContentDTO(v JsonMessageContentDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeJsonMessageContentDTO performs a merge with any union data inside the PyrisMessage_Contents_Item, using the provided JsonMessageContentDTO
func (t *PyrisMessage_Contents_Item) MergeJsonMessageContentDTO(v JsonMessageContentDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsToolMessageContentDTO returns the union data inside the PyrisMessage_Contents_Item as a ToolMessageContentDTO
func (t PyrisMessage_Contents_Item) AsToolMessageContentDTO() (ToolMessageContentDTO, error) {
	var body ToolMessageContentDTO
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromToolMessageContentDTO overwrites any union data inside the PyrisMessage_Contents_Item as the provided ToolMessageContentDTO
func (t *PyrisMessage_Contents_Item) FromToolMessageContentDTO(v ToolMessageContentDTO) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeToolMessageContentDTO performs a merge with any union data inside the PyrisMessage_Contents_Item, using the provided ToolMessageContentDTO
func (t *PyrisMessage_Contents_Item) MergeToolMessageContentDTO(v ToolMessageContentDTO) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

func (t PyrisMessage_Contents_Item) MarshalJSON() ([]byte, error) {
	b, err := t.union.MarshalJSON()
	return b, err
}

func (t *PyrisMessage_Contents_Item) UnmarshalJSON(b []byte) error {
	err := t.union.UnmarshalJSON(b)
	return err
}

// AsRequestErrorDetail0 returns the union data inside the RequestError_Detail as a RequestErrorDetail0
func (t RequestError_Detail) AsRequestErrorDetail0() (RequestErrorDetail0, error) {
	var body RequestErrorDetail0
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromRequestErrorDetail0 overwrites any union data inside the RequestError_Detail as the provided RequestErrorDetail0
func (t *RequestError_Detail) FromRequestErrorDetail0(v RequestErrorDetail0) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeRequestErrorDetail0 performs a merge with any union data inside the RequestError_Detail, using the provided RequestErrorDetail0
func (t *RequestError_Detail) MergeRequestErrorDetail0(v RequestErrorDetail0) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

// AsRequestErrorDetail1 returns the union data inside the RequestError_Detail as a RequestErrorDetail1
func (t RequestError_Detail) AsRequestErrorDetail1() (RequestErrorDetail1, error) {
	var body RequestErrorDetail1
	err := runtime.JSONUnmarshal(t.union, &body)
	return body, err
}

// FromRequestErrorDetail1 overwrites any union data inside the RequestError_Detail as the provided RequestErrorDetail1
func (t *RequestError_Detail) FromRequestErrorDetail1(v RequestErrorDetail1) error {
	b, err := runtime.JSONMarshal(v)
	t.union = b
	return err
}

// MergeRequestErrorDetail1 performs a merge with any union data inside the RequestError_Detail, using the provided RequestErrorDetail1
func (t *RequestError_Detail) MergeRequestErrorDetail1(v RequestErrorDetail1) error {
	b, err := runtime.JSONMarshal(v)
	if err != nil {
		return err
	}

	merged, err := runtime.JSONMerge(t.union, b)
	t.union = merged
	return err
}

func (t RequestError_Detail) MarshalJSON() ([]byte, error) {
	b, err := t.union.MarshalJSON()
	return b, err
}

func (t *RequestError_Detail) UnmarshalJSON(b []byte) error {
	err := t.union.UnmarshalJSON(b)
	return err
}

// ServerInterface represents all server handlers.
type ServerInterface interface {
	// FaqIngestionState Get FAQ ingestion state
	// (GET /api/v1/courses/{course_id}/faqs/{faq_id}/ingestion-state)
	FaqIngestionState(w http.ResponseWriter, r *http.Request, courseId int, faqId int, params FaqIngestionStateParams)
	// IngestionCensus Get Course Ingestion Census
	// (GET /api/v1/courses/{course_id}/ingestion-census)
	IngestionCensus(w http.ResponseWriter, r *http.Request, courseId int, params IngestionCensusParams)
	// LectureIngestionState Get Lecture Unit Ingestion State
	// (GET /api/v1/courses/{course_id}/lectures/{lecture_id}/lectureUnits/{lecture_unit_id}/ingestion-state)
	LectureIngestionState(w http.ResponseWriter, r *http.Request, courseId int, lectureId int, lectureUnitId int, params LectureIngestionStateParams)
	// FaqCensus Get Faq Census
	// (GET /api/v1/faq-census)
	FaqCensus(w http.ResponseWriter, r *http.Request, params FaqCensusParams)
	// Health Health
	// (GET /api/v1/health/)
	Health(w http.ResponseWriter, r *http.Request, params HealthParams)
	// RunAutonomousTutor Run Autonomous Tutor Pipeline
	// (POST /api/v1/pipelines/autonomous-tutor/run)
	RunAutonomousTutor(w http.ResponseWriter, r *http.Request)
	// RunChat Run Chat Pipeline
	// (POST /api/v1/pipelines/chat/run)
	RunChat(w http.ResponseWriter, r *http.Request, params RunChatParams)
	// RunCompetencyExtraction Run Competency Extraction Pipeline
	// (POST /api/v1/pipelines/competency-extraction/run)
	RunCompetencyExtraction(w http.ResponseWriter, r *http.Request)
	// RunGlobalSearch Run Global Search Pipeline
	// (POST /api/v1/pipelines/global-search/run)
	RunGlobalSearch(w http.ResponseWriter, r *http.Request)
	// RunInconsistencyCheck Run Inconsistency Check Pipeline
	// (POST /api/v1/pipelines/inconsistency-check/run)
	RunInconsistencyCheck(w http.ResponseWriter, r *http.Request)
	// RunRewriting Run Rewriting Pipeline
	// (POST /api/v1/pipelines/rewriting/run)
	RunRewriting(w http.ResponseWriter, r *http.Request)
	// RunStruggleIntervention Run Struggle Intervention Pipeline
	// (POST /api/v1/pipelines/struggle-intervention/run)
	RunStruggleIntervention(w http.ResponseWriter, r *http.Request)
	// RunTutorSuggestion Run Communication Tutor Suggestions Pipeline
	// (POST /api/v1/pipelines/tutor-suggestion/run)
	RunTutorSuggestion(w http.ResponseWriter, r *http.Request)
	// Variants Get Pipeline
	// (GET /api/v1/pipelines/{feature}/variants)
	Variants(w http.ResponseWriter, r *http.Request, feature string)
	// SearchLectures Lecture Search
	// (POST /api/v1/search/lectures)
	SearchLectures(w http.ResponseWriter, r *http.Request)
	// DeleteFaqs Faq Deletion Webhook
	// (POST /api/v1/webhooks/faqs/delete)
	DeleteFaqs(w http.ResponseWriter, r *http.Request)
	// IngestFaq Faq Ingestion Webhook
	// (POST /api/v1/webhooks/faqs/ingest)
	IngestFaq(w http.ResponseWriter, r *http.Request)
	// DeleteLectures Lecture Deletion Webhook
	// (POST /api/v1/webhooks/lectures/delete)
	DeleteLectures(w http.ResponseWriter, r *http.Request)
	// UpdateLectureMetadata Lecture Metadata Webhook
	// (POST /api/v1/webhooks/lectures/metadata)
	UpdateLectureMetadata(w http.ResponseWriter, r *http.Request)
	// UpdateLectureVisibility Lecture Visibility Webhook
	// (POST /api/v1/webhooks/lectures/visibility)
	UpdateLectureVisibility(w http.ResponseWriter, r *http.Request)
}

// ServerInterfaceWrapper converts contexts to parameters.
type ServerInterfaceWrapper struct {
	Handler            ServerInterface
	HandlerMiddlewares []MiddlewareFunc
	ErrorHandlerFunc   func(w http.ResponseWriter, r *http.Request, err error)
}

type MiddlewareFunc func(http.Handler) http.Handler

// FaqIngestionState operation middleware
func (siw *ServerInterfaceWrapper) FaqIngestionState(w http.ResponseWriter, r *http.Request) {

	var err error
	_ = err

	// ------------- Path parameter "course_id" -------------
	var courseId int

	err = runtime.BindStyledParameterWithOptions("simple", "course_id", r.PathValue("course_id"), &courseId, runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationPath, Explode: false, Required: true, Type: "integer", Format: "int64", ValueIsUnescaped: true})
	if err != nil {
		siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "course_id", Err: err})
		return
	}

	// ------------- Path parameter "faq_id" -------------
	var faqId int

	err = runtime.BindStyledParameterWithOptions("simple", "faq_id", r.PathValue("faq_id"), &faqId, runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationPath, Explode: false, Required: true, Type: "integer", Format: "int64", ValueIsUnescaped: true})
	if err != nil {
		siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "faq_id", Err: err})
		return
	}

	// Parameter object where we will unmarshal all parameters from the context
	var params FaqIngestionStateParams

	// ------------- Required query parameter "base_url" -------------

	err = runtime.BindQueryParameterWithOptions("form", true, true, "base_url", r.URL.Query(), &params.BaseUrl, runtime.BindQueryParameterOptions{Type: "string", Format: ""})
	if err != nil {
		var requiredError *runtime.RequiredParameterError
		if errors.As(err, &requiredError) {
			siw.ErrorHandlerFunc(w, r, &RequiredParamError{ParamName: "base_url"})
		} else {
			siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "base_url", Err: err})
		}
		return
	}

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.FaqIngestionState(w, r, courseId, faqId, params)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// IngestionCensus operation middleware
func (siw *ServerInterfaceWrapper) IngestionCensus(w http.ResponseWriter, r *http.Request) {

	var err error
	_ = err

	// ------------- Path parameter "course_id" -------------
	var courseId int

	err = runtime.BindStyledParameterWithOptions("simple", "course_id", r.PathValue("course_id"), &courseId, runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationPath, Explode: false, Required: true, Type: "integer", Format: "int64", ValueIsUnescaped: true})
	if err != nil {
		siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "course_id", Err: err})
		return
	}

	// Parameter object where we will unmarshal all parameters from the context
	var params IngestionCensusParams

	// ------------- Required query parameter "base_url" -------------

	err = runtime.BindQueryParameterWithOptions("form", true, true, "base_url", r.URL.Query(), &params.BaseUrl, runtime.BindQueryParameterOptions{Type: "string", Format: ""})
	if err != nil {
		var requiredError *runtime.RequiredParameterError
		if errors.As(err, &requiredError) {
			siw.ErrorHandlerFunc(w, r, &RequiredParamError{ParamName: "base_url"})
		} else {
			siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "base_url", Err: err})
		}
		return
	}

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.IngestionCensus(w, r, courseId, params)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// LectureIngestionState operation middleware
func (siw *ServerInterfaceWrapper) LectureIngestionState(w http.ResponseWriter, r *http.Request) {

	var err error
	_ = err

	// ------------- Path parameter "course_id" -------------
	var courseId int

	err = runtime.BindStyledParameterWithOptions("simple", "course_id", r.PathValue("course_id"), &courseId, runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationPath, Explode: false, Required: true, Type: "integer", Format: "int64", ValueIsUnescaped: true})
	if err != nil {
		siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "course_id", Err: err})
		return
	}

	// ------------- Path parameter "lecture_id" -------------
	var lectureId int

	err = runtime.BindStyledParameterWithOptions("simple", "lecture_id", r.PathValue("lecture_id"), &lectureId, runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationPath, Explode: false, Required: true, Type: "integer", Format: "int64", ValueIsUnescaped: true})
	if err != nil {
		siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "lecture_id", Err: err})
		return
	}

	// ------------- Path parameter "lecture_unit_id" -------------
	var lectureUnitId int

	err = runtime.BindStyledParameterWithOptions("simple", "lecture_unit_id", r.PathValue("lecture_unit_id"), &lectureUnitId, runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationPath, Explode: false, Required: true, Type: "integer", Format: "int64", ValueIsUnescaped: true})
	if err != nil {
		siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "lecture_unit_id", Err: err})
		return
	}

	// Parameter object where we will unmarshal all parameters from the context
	var params LectureIngestionStateParams

	// ------------- Required query parameter "base_url" -------------

	err = runtime.BindQueryParameterWithOptions("form", true, true, "base_url", r.URL.Query(), &params.BaseUrl, runtime.BindQueryParameterOptions{Type: "string", Format: ""})
	if err != nil {
		var requiredError *runtime.RequiredParameterError
		if errors.As(err, &requiredError) {
			siw.ErrorHandlerFunc(w, r, &RequiredParamError{ParamName: "base_url"})
		} else {
			siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "base_url", Err: err})
		}
		return
	}

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.LectureIngestionState(w, r, courseId, lectureId, lectureUnitId, params)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// FaqCensus operation middleware
func (siw *ServerInterfaceWrapper) FaqCensus(w http.ResponseWriter, r *http.Request) {

	var err error
	_ = err

	// Parameter object where we will unmarshal all parameters from the context
	var params FaqCensusParams

	// ------------- Required query parameter "base_url" -------------

	err = runtime.BindQueryParameterWithOptions("form", true, true, "base_url", r.URL.Query(), &params.BaseUrl, runtime.BindQueryParameterOptions{Type: "string", Format: ""})
	if err != nil {
		var requiredError *runtime.RequiredParameterError
		if errors.As(err, &requiredError) {
			siw.ErrorHandlerFunc(w, r, &RequiredParamError{ParamName: "base_url"})
		} else {
			siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "base_url", Err: err})
		}
		return
	}

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.FaqCensus(w, r, params)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// Health operation middleware
func (siw *ServerInterfaceWrapper) Health(w http.ResponseWriter, r *http.Request) {

	var err error
	_ = err

	// Parameter object where we will unmarshal all parameters from the context
	var params HealthParams

	headers := r.Header

	// ------------- Optional header parameter "X-Artemis-Base-Url" -------------
	if valueList, found := headers[http.CanonicalHeaderKey("X-Artemis-Base-Url")]; found {
		var XArtemisBaseUrl string
		n := len(valueList)
		if n != 1 {
			siw.ErrorHandlerFunc(w, r, &TooManyValuesForParamError{ParamName: "X-Artemis-Base-Url", Count: n})
			return
		}

		err = runtime.BindStyledParameterWithOptions("simple", "X-Artemis-Base-Url", valueList[0], &XArtemisBaseUrl, runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationHeader, Explode: false, Required: false, Type: "string", Format: ""})
		if err != nil {
			siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "X-Artemis-Base-Url", Err: err})
			return
		}

		params.XArtemisBaseUrl = &XArtemisBaseUrl

	}

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.Health(w, r, params)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// RunAutonomousTutor operation middleware
func (siw *ServerInterfaceWrapper) RunAutonomousTutor(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.RunAutonomousTutor(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// RunChat operation middleware
func (siw *ServerInterfaceWrapper) RunChat(w http.ResponseWriter, r *http.Request) {

	var err error
	_ = err

	// Parameter object where we will unmarshal all parameters from the context
	var params RunChatParams

	// ------------- Optional query parameter "event" -------------

	err = runtime.BindQueryParameterWithOptions("form", true, false, "event", r.URL.Query(), &params.Event, runtime.BindQueryParameterOptions{Type: "string", Format: ""})
	if err != nil {
		var requiredError *runtime.RequiredParameterError
		if errors.As(err, &requiredError) {
			siw.ErrorHandlerFunc(w, r, &RequiredParamError{ParamName: "event"})
		} else {
			siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "event", Err: err})
		}
		return
	}

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.RunChat(w, r, params)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// RunCompetencyExtraction operation middleware
func (siw *ServerInterfaceWrapper) RunCompetencyExtraction(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.RunCompetencyExtraction(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// RunGlobalSearch operation middleware
func (siw *ServerInterfaceWrapper) RunGlobalSearch(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.RunGlobalSearch(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// RunInconsistencyCheck operation middleware
func (siw *ServerInterfaceWrapper) RunInconsistencyCheck(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.RunInconsistencyCheck(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// RunRewriting operation middleware
func (siw *ServerInterfaceWrapper) RunRewriting(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.RunRewriting(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// RunStruggleIntervention operation middleware
func (siw *ServerInterfaceWrapper) RunStruggleIntervention(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.RunStruggleIntervention(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// RunTutorSuggestion operation middleware
func (siw *ServerInterfaceWrapper) RunTutorSuggestion(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.RunTutorSuggestion(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// Variants operation middleware
func (siw *ServerInterfaceWrapper) Variants(w http.ResponseWriter, r *http.Request) {

	var err error
	_ = err

	// ------------- Path parameter "feature" -------------
	var feature string

	err = runtime.BindStyledParameterWithOptions("simple", "feature", r.PathValue("feature"), &feature, runtime.BindStyledParameterOptions{ParamLocation: runtime.ParamLocationPath, Explode: false, Required: true, Type: "string", Format: "", ValueIsUnescaped: true})
	if err != nil {
		siw.ErrorHandlerFunc(w, r, &InvalidParamFormatError{ParamName: "feature", Err: err})
		return
	}

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.Variants(w, r, feature)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// SearchLectures operation middleware
func (siw *ServerInterfaceWrapper) SearchLectures(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.SearchLectures(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// DeleteFaqs operation middleware
func (siw *ServerInterfaceWrapper) DeleteFaqs(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.DeleteFaqs(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// IngestFaq operation middleware
func (siw *ServerInterfaceWrapper) IngestFaq(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.IngestFaq(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// DeleteLectures operation middleware
func (siw *ServerInterfaceWrapper) DeleteLectures(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.DeleteLectures(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// UpdateLectureMetadata operation middleware
func (siw *ServerInterfaceWrapper) UpdateLectureMetadata(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.UpdateLectureMetadata(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

// UpdateLectureVisibility operation middleware
func (siw *ServerInterfaceWrapper) UpdateLectureVisibility(w http.ResponseWriter, r *http.Request) {

	handler := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		siw.Handler.UpdateLectureVisibility(w, r)
	}))

	for _, middleware := range siw.HandlerMiddlewares {
		handler = middleware(handler)
	}

	handler.ServeHTTP(w, r)
}

type UnescapedCookieParamError struct {
	ParamName string
	Err       error
}

func (e *UnescapedCookieParamError) Error() string {
	return fmt.Sprintf("error unescaping cookie parameter '%s'", e.ParamName)
}

func (e *UnescapedCookieParamError) Unwrap() error {
	return e.Err
}

type UnmarshalingParamError struct {
	ParamName string
	Err       error
}

func (e *UnmarshalingParamError) Error() string {
	return fmt.Sprintf("Error unmarshaling parameter %s as JSON: %s", e.ParamName, e.Err.Error())
}

func (e *UnmarshalingParamError) Unwrap() error {
	return e.Err
}

type RequiredParamError struct {
	ParamName string
}

func (e *RequiredParamError) Error() string {
	return fmt.Sprintf("Query argument %s is required, but not found", e.ParamName)
}

type RequiredHeaderError struct {
	ParamName string
	Err       error
}

func (e *RequiredHeaderError) Error() string {
	return fmt.Sprintf("Header parameter %s is required, but not found", e.ParamName)
}

func (e *RequiredHeaderError) Unwrap() error {
	return e.Err
}

type InvalidParamFormatError struct {
	ParamName string
	Err       error
}

func (e *InvalidParamFormatError) Error() string {
	return fmt.Sprintf("Invalid format for parameter %s: %s", e.ParamName, e.Err.Error())
}

func (e *InvalidParamFormatError) Unwrap() error {
	return e.Err
}

type TooManyValuesForParamError struct {
	ParamName string
	Count     int
}

func (e *TooManyValuesForParamError) Error() string {
	return fmt.Sprintf("Expected one value for %s, got %d", e.ParamName, e.Count)
}

// Handler creates http.Handler with routing matching OpenAPI spec.
func Handler(si ServerInterface) http.Handler {
	return HandlerWithOptions(si, StdHTTPServerOptions{})
}

// ServeMux is an abstraction of [http.ServeMux].
type ServeMux interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
	http.Handler
}

type StdHTTPServerOptions struct {
	BaseURL          string
	BaseRouter       ServeMux
	Middlewares      []MiddlewareFunc
	ErrorHandlerFunc func(w http.ResponseWriter, r *http.Request, err error)
}

// HandlerFromMux creates http.Handler with routing matching OpenAPI spec based on the provided mux.
func HandlerFromMux(si ServerInterface, m ServeMux) http.Handler {
	return HandlerWithOptions(si, StdHTTPServerOptions{
		BaseRouter: m,
	})
}

func HandlerFromMuxWithBaseURL(si ServerInterface, m ServeMux, baseURL string) http.Handler {
	return HandlerWithOptions(si, StdHTTPServerOptions{
		BaseURL:    baseURL,
		BaseRouter: m,
	})
}

// HandlerWithOptions creates http.Handler with additional options
func HandlerWithOptions(si ServerInterface, options StdHTTPServerOptions) http.Handler {
	m := options.BaseRouter

	if m == nil {
		m = http.NewServeMux()
	}
	if options.ErrorHandlerFunc == nil {
		options.ErrorHandlerFunc = func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, err.Error(), http.StatusBadRequest)
		}
	}

	wrapper := ServerInterfaceWrapper{
		Handler:            si,
		HandlerMiddlewares: options.Middlewares,
		ErrorHandlerFunc:   options.ErrorHandlerFunc,
	}

	m.HandleFunc(http.MethodGet+" "+options.BaseURL+"/api/v1/courses/{course_id}/faqs/{faq_id}/ingestion-state", wrapper.FaqIngestionState)
	m.HandleFunc(http.MethodGet+" "+options.BaseURL+"/api/v1/courses/{course_id}/ingestion-census", wrapper.IngestionCensus)
	m.HandleFunc(http.MethodGet+" "+options.BaseURL+"/api/v1/courses/{course_id}/lectures/{lecture_id}/lectureUnits/{lecture_unit_id}/ingestion-state", wrapper.LectureIngestionState)
	m.HandleFunc(http.MethodGet+" "+options.BaseURL+"/api/v1/faq-census", wrapper.FaqCensus)
	m.HandleFunc(http.MethodGet+" "+options.BaseURL+"/api/v1/health/{$}", wrapper.Health)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/pipelines/autonomous-tutor/run", wrapper.RunAutonomousTutor)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/pipelines/chat/run", wrapper.RunChat)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/pipelines/competency-extraction/run", wrapper.RunCompetencyExtraction)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/pipelines/global-search/run", wrapper.RunGlobalSearch)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/pipelines/inconsistency-check/run", wrapper.RunInconsistencyCheck)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/pipelines/rewriting/run", wrapper.RunRewriting)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/pipelines/struggle-intervention/run", wrapper.RunStruggleIntervention)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/pipelines/tutor-suggestion/run", wrapper.RunTutorSuggestion)
	m.HandleFunc(http.MethodGet+" "+options.BaseURL+"/api/v1/pipelines/{feature}/variants", wrapper.Variants)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/search/lectures", wrapper.SearchLectures)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/webhooks/faqs/delete", wrapper.DeleteFaqs)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/webhooks/faqs/ingest", wrapper.IngestFaq)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/webhooks/lectures/delete", wrapper.DeleteLectures)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/webhooks/lectures/metadata", wrapper.UpdateLectureMetadata)
	m.HandleFunc(http.MethodPost+" "+options.BaseURL+"/api/v1/webhooks/lectures/visibility", wrapper.UpdateLectureVisibility)

	return m
}
