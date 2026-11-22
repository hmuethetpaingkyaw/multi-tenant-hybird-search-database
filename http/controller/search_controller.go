package controller

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"multi-tenant-hybrid-search/constants"
	"multi-tenant-hybrid-search/domain"
	"multi-tenant-hybrid-search/http/request"
	"multi-tenant-hybrid-search/http/response"
)

// SearchUsecasePort is what SearchController needs from the use case layer.
type SearchUsecasePort interface {
	Semantic(ctx context.Context, id domain.Identity, query string, limit *int) ([]domain.SearchResult, error)
	Keyword(ctx context.Context, id domain.Identity, query string, limit *int) ([]domain.SearchResult, error)
	Hybrid(ctx context.Context, id domain.Identity, query string, limit *int) ([]domain.SearchResult, error)
}

type SearchController struct{ searchUsecase SearchUsecasePort }

func NewSearchController(searchUsecase SearchUsecasePort) *SearchController {
	return &SearchController{searchUsecase: searchUsecase}
}

// Semantic handles POST /api/v1/search/semantic.
//
//	@Summary	Semantic search over the caller's documents
//	@Tags		Search
//	@Accept		json
//	@Produce	json
//	@Security	BearerAuth
//	@Param		search	body	request.SearchRequest	true	"Query"
//	@Success	200	{object}	response.SearchResponse
//	@Failure	400	{object}	response.ErrorResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	413	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Failure	503	{object}	response.ErrorResponse
//	@Router		/api/v1/search/semantic [post]
func (co *SearchController) Semantic(c *gin.Context) {
	id, err := identityOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	var req request.SearchRequest
	if err := bindStrictJSON(c, &req, constants.MaxSearchBodyBytes); err != nil {
		fail(c, err)
		return
	}
	if err := req.Validate(); err != nil {
		fail(c, err)
		return
	}
	results, err := co.searchUsecase.Semantic(c.Request.Context(), id, req.QueryText(), req.Limit)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, response.ToSearchResponse(results))
}

// search is the body shared by all three search handlers: parse identity, bind, validate, then run one.
func (co *SearchController) search(c *gin.Context, run func(context.Context, domain.Identity, string, *int) ([]domain.SearchResult, error)) {
	id, err := identityOf(c)
	if err != nil {
		fail(c, err)
		return
	}
	var req request.SearchRequest
	if err := bindStrictJSON(c, &req, constants.MaxSearchBodyBytes); err != nil {
		fail(c, err)
		return
	}
	if err := req.Validate(); err != nil {
		fail(c, err)
		return
	}
	results, err := run(c.Request.Context(), id, req.QueryText(), req.Limit)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, response.ToSearchResponse(results))
}

// Keyword handles POST /api/v1/search/keyword.
//
//	@Summary	Keyword (BM25) search over the caller's documents
//	@Description	Ranks documents by BM25 relevance over title and content. `score` is the raw BM25 score: higher is better, but it is unbounded and not comparable to the other searches' scores. This endpoint does not use the embedding service, so it keeps working while that service is down, and it covers every document, including ones stored before embeddings existed.
//	@Tags		Search
//	@Accept		json
//	@Produce	json
//	@Security	BearerAuth
//	@Param		search	body	request.SearchRequest	true	"Query"
//	@Success	200	{object}	response.SearchResponse
//	@Failure	400	{object}	response.ErrorResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	413	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Router		/api/v1/search/keyword [post]
func (co *SearchController) Keyword(c *gin.Context) {
	co.search(c, co.searchUsecase.Keyword)
}

// Hybrid handles POST /api/v1/search.
//
//	@Summary	Hybrid search (BM25 + semantic, fused with RRF)
//	@Description	Runs the keyword and semantic searches and merges their rankings with Reciprocal Rank Fusion, so a document found by both outranks one found by only one. `score` is the RRF score (small, e.g. 0.0325) and is not comparable to the other searches' scores. Needs the embedding service: if it is unavailable the request fails with 503 rather than silently returning keyword-only results, and /api/v1/search/keyword is the explicit fallback.
//	@Tags		Search
//	@Accept		json
//	@Produce	json
//	@Security	BearerAuth
//	@Param		search	body	request.SearchRequest	true	"Query"
//	@Success	200	{object}	response.SearchResponse
//	@Failure	400	{object}	response.ErrorResponse
//	@Failure	401	{object}	response.ErrorResponse
//	@Failure	413	{object}	response.ErrorResponse
//	@Failure	500	{object}	response.ErrorResponse
//	@Failure	503	{object}	response.ErrorResponse
//	@Router		/api/v1/search [post]
func (co *SearchController) Hybrid(c *gin.Context) {
	co.search(c, co.searchUsecase.Hybrid)
}
