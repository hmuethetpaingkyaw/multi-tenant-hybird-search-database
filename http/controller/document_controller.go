package controller

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"multi-tenant-hybrid-search/constants"
	"multi-tenant-hybrid-search/domain"
	"multi-tenant-hybrid-search/http/request"
	"multi-tenant-hybrid-search/http/response"
	"multi-tenant-hybrid-search/usecase"
)

// DocumentUsecasePort is what DocumentController needs from the use case layer.
type DocumentUsecasePort interface {
	Create(ctx context.Context, id domain.Identity, in domain.DocumentInput) (domain.Document, error)
	Get(ctx context.Context, id domain.Identity, docID string) (domain.Document, error)
	List(ctx context.Context, id domain.Identity, limit, offset *int) (usecase.DocumentListResult, error)
	Update(ctx context.Context, id domain.Identity, docID string, in domain.DocumentInput) (domain.Document, error)
	Delete(ctx context.Context, id domain.Identity, docID string) error
}

type DocumentController struct{ documentUsecase DocumentUsecasePort }

func NewDocumentController(documentUsecase DocumentUsecasePort) *DocumentController {
	return &DocumentController{documentUsecase: documentUsecase}
}

// Create handles POST /api/v1/documents.
//
//	@Summary	Create a document (embedded for semantic search)
//	@Tags		Documents
//	@Accept		json
//	@Produce	json
//	@Security	BearerAuth
//	@Param		document	body	request.DocumentRequest	true	"Document"
//	@Success	201	{object}	response.DocumentDTO
//	@Failure	400	{object}	response.ErrorResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	413	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Failure	503	{object}	response.ErrorResponse
//	@Router		/api/v1/documents [post]
func (co *DocumentController) Create(c *gin.Context) {
	id, in, err := co.identityAndInput(c)
	if err != nil {
		fail(c, err)
		return
	}
	doc, err := co.documentUsecase.Create(c.Request.Context(), id, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, response.ToDocumentDTO(doc))
}

// List handles GET /api/v1/documents.
//
//	@Summary	List documents, newest first
//	@Tags		Documents
//	@Produce	json
//	@Security	BearerAuth
//	@Param		limit	query	int	false	"Page size (values above 100 are clamped to 100)"	minimum(1)	default(20)
//	@Param		offset	query	int	false	"Rows to skip (default 0)"	minimum(0)
//	@Success	200	{object}	response.DocumentListResponse
//	@Failure	400	{object}	response.ErrorResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Router		/api/v1/documents [get]
func (co *DocumentController) List(c *gin.Context) {
	id, err := identityOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	req, err := request.NewDocumentListRequest(queryParam(c, "limit"), queryParam(c, "offset"))
	if err != nil {
		fail(c, err)
		return
	}
	res, err := co.documentUsecase.List(c.Request.Context(), id, req.Limit, req.Offset)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, response.ToDocumentListResponse(res.Documents, res.Limit, res.Offset))
}

// Get handles GET /api/v1/documents/:id.
//
//	@Summary	Get a document
//	@Tags		Documents
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id	path	string	true	"Document ID"	format(uuid)
//	@Success	200	{object}	response.DocumentDTO
//	@Failure	400	{object}	response.ErrorResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	404	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Router		/api/v1/documents/{id} [get]
func (co *DocumentController) Get(c *gin.Context) {
	id, err := identityOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	docID, err := documentIDParam(c)
	if err != nil {
		fail(c, err)
		return
	}
	doc, err := co.documentUsecase.Get(c.Request.Context(), id, docID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, response.ToDocumentDTO(doc))
}

// Update handles PUT /api/v1/documents/:id (full replace of title and content).
//
//	@Summary	Replace a document's title and content
//	@Tags		Documents
//	@Accept		json
//	@Produce	json
//	@Security	BearerAuth
//	@Param		id	path	string	true	"Document ID"	format(uuid)
//	@Param		document	body	request.DocumentRequest	true	"Document"
//	@Success	200	{object}	response.DocumentDTO
//	@Failure	400	{object}	response.ErrorResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	404	{object}	response.ErrorResponse
//	@Failure	413	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Failure	503	{object}	response.ErrorResponse
//	@Router		/api/v1/documents/{id} [put]
func (co *DocumentController) Update(c *gin.Context) {
	docID, err := documentIDParam(c)
	if err != nil {
		fail(c, err)
		return
	}
	id, in, err := co.identityAndInput(c)
	if err != nil {
		fail(c, err)
		return
	}
	doc, err := co.documentUsecase.Update(c.Request.Context(), id, docID, in)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, response.ToDocumentDTO(doc))
}

// Delete handles DELETE /api/v1/documents/:id.
//
//	@Summary	Delete a document
//	@Tags		Documents
//	@Security	BearerAuth
//	@Param		id	path	string	true	"Document ID"	format(uuid)
//	@Success	204
//	@Failure	400	{object}	response.ErrorResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	404	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Router		/api/v1/documents/{id} [delete]
func (co *DocumentController) Delete(c *gin.Context) {
	id, err := identityOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	docID, err := documentIDParam(c)
	if err != nil {
		fail(c, err)
		return
	}
	if err := co.documentUsecase.Delete(c.Request.Context(), id, docID); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// identityAndInput authenticates, strictly decodes {"title","content"} and validates it.
func (co *DocumentController) identityAndInput(c *gin.Context) (domain.Identity, domain.DocumentInput, error) {
	id, err := identityOf(c)
	if err != nil {
		return id, domain.DocumentInput{}, err
	}
	var req request.DocumentRequest
	if err := bindStrictJSON(c, &req, constants.MaxDocumentBodyBytes); err != nil {
		return id, domain.DocumentInput{}, err
	}
	if err := req.Validate(); err != nil {
		return id, domain.DocumentInput{}, err
	}
	return id, req.ToInput(), nil
}

// queryParam returns a pointer to the raw query value, or nil when the parameter is absent.
func queryParam(c *gin.Context, key string) *string {
	if v, ok := c.GetQuery(key); ok {
		return &v
	}
	return nil
}
