package canvas

import (
	"context"
	"fmt"
)

type postedGradePayload struct {
	PostedGrade string `json:"posted_grade"`
}

type setGradePayload struct {
	Submission postedGradePayload `json:"submission"`
}

type textCommentPayload struct {
	TextComment string `json:"text_comment"`
}

type addCommentPayload struct {
	Comment textCommentPayload `json:"comment"`
}

type gradeRubricPayload struct {
	RubricAssessment map[string]any `json:"rubric_assessment"`
}

type importGradesPayload struct {
	GradeData map[string]string `json:"grade_data"`
}

// SetGrade sets a posted grade for a specific user's submission.
func SetGrade(ctx context.Context, client *Client, courseID, assignmentID, userID, score string) (Submission, error) {
	var sub Submission
	err := putJSON(ctx, client, fmt.Sprintf(
		"/api/v1/courses/%s/assignments/%s/submissions/%s",
		courseID, assignmentID, userID,
	), setGradePayload{Submission: postedGradePayload{PostedGrade: score}}, &sub)
	if err != nil {
		return sub, fmt.Errorf("set grade for user %s assignment %s in course %s: %w", userID, assignmentID, courseID, err)
	}

	return sub, nil
}

// AddComment adds a text comment to a specific user's submission.
func AddComment(ctx context.Context, client *Client, courseID, assignmentID, userID, comment string) (Submission, error) {
	var sub Submission
	err := putJSON(ctx, client, fmt.Sprintf(
		"/api/v1/courses/%s/assignments/%s/submissions/%s",
		courseID, assignmentID, userID,
	), addCommentPayload{Comment: textCommentPayload{TextComment: comment}}, &sub)
	if err != nil {
		return sub, fmt.Errorf("add comment for user %s assignment %s in course %s: %w", userID, assignmentID, courseID, err)
	}

	return sub, nil
}

// GradeRubric submits a rubric assessment for a specific user's submission.
func GradeRubric(ctx context.Context, client *Client, courseID, assignmentID, userID string, rubricAssessment map[string]any) (Submission, error) {
	var sub Submission
	err := putJSON(ctx, client, fmt.Sprintf(
		"/api/v1/courses/%s/assignments/%s/submissions/%s",
		courseID, assignmentID, userID,
	), gradeRubricPayload{RubricAssessment: rubricAssessment}, &sub)
	if err != nil {
		return sub, fmt.Errorf("grade rubric for user %s assignment %s in course %s: %w", userID, assignmentID, courseID, err)
	}
	return sub, nil
}

// GradeImportResult holds the result of a bulk grade import.
type GradeImportResult struct {
	Submissions []Submission `json:"submissions"`
}

// ImportGrades posts a batch of grades for an assignment.
func ImportGrades(ctx context.Context, client *Client, courseID, assignmentID string, gradeData map[string]string) ([]Submission, error) {
	var submissions []Submission
	err := postJSON(ctx, client, fmt.Sprintf(
		"/api/v1/courses/%s/assignments/%s/submissions/update_grades",
		courseID, assignmentID,
	), importGradesPayload{GradeData: gradeData}, &submissions)
	if err != nil {
		return nil, fmt.Errorf("import grades for assignment %s in course %s: %w", assignmentID, courseID, err)
	}

	return submissions, nil
}
