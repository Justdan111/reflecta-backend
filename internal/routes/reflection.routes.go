package routes

import (
	"github.com/gofiber/fiber/v2"

	"reflecta/internal/controllers"
	"reflecta/internal/middleware"
)

func ReflectionRoutes(app *fiber.App) {
	api := app.Group("/api/reflections", middleware.AuthMiddleware)

	api.Post("/", controllers.CreateReflection)
	api.Get("/", controllers.ListReflections)
	api.Delete("/", controllers.DeleteAllReflections)
	api.Get("/weekly", controllers.WeeklySummary)
	api.Get("/weekly/reflection", controllers.WeeklyReflection)
	api.Get("/insights", controllers.PersonalInsights)
	api.Get("/export", controllers.ExportReflections)
	api.Put("/:id", controllers.UpdateReflection)
	api.Delete("/:id", controllers.DeleteReflection)

}
